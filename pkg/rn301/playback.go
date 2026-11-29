package rn301

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// sourceTags maps Input_Sel values to the element used for that source's
// Play_Info / Play_Control / List_Control commands.
var sourceTags = map[string]string{
	"TUNER":     "Tuner",
	"NET RADIO": "NET_RADIO",
	"Spotify":   "Spotify",
	"SERVER":    "SERVER",
	"AirPlay":   "AirPlay",
}

// SourceTag returns the command element for an Input_Sel value, or false
// for inputs without one (CD, OPTICAL, LINE1, …).
func SourceTag(input string) (string, bool) {
	t, found := sourceTags[input]
	return t, found
}

// NormalizeSource maps an input name or a source tag, typed in any case
// ("netradio", "NET RADIO", "server"), to the source tag.
func NormalizeSource(s string) (string, error) {
	key := inputKey(s)
	for in, tag := range sourceTags {
		if inputKey(in) == key || inputKey(tag) == key {
			return tag, nil
		}
	}
	return "", usageErr("unknown source %q; valid sources: netradio, server, spotify, airplay, tuner", s)
}

// resolveSource returns the tag for source, or for the current input when
// source is empty.
func (c *Client) resolveSource(ctx context.Context, source string) (string, error) {
	if source != "" {
		return NormalizeSource(source)
	}
	in, err := c.Input(ctx)
	if err != nil {
		return "", err
	}
	tag, found := SourceTag(in)
	if !found {
		return "", errorf(KindUnsupported, "input %s has no playback or now-playing information", in)
	}
	return tag, nil
}

// NowPlaying is a normalized Play_Info for any source.
type NowPlaying struct {
	Source   string     `json:"source"`
	Ready    bool       `json:"ready"`
	Playback string     `json:"playback,omitempty"`
	Station  string     `json:"station,omitempty"`
	Artist   string     `json:"artist,omitempty"`
	Album    string     `json:"album,omitempty"`
	Song     string     `json:"song,omitempty"`
	PlayTime *int       `json:"play_time,omitempty"`
	Shuffle  *bool      `json:"shuffle,omitempty"`
	Repeat   string     `json:"repeat,omitempty"`
	Tuner    *TunerInfo `json:"tuner,omitempty"`
}

type playInfoReply struct {
	Src struct {
		Info struct {
			Availability string  `xml:"Feature_Availability"`
			Playback     string  `xml:"Playback_Info"`
			PlayTime     *string `xml:"Play_Time"`
			PlayMode     *struct {
				Repeat  string `xml:"Repeat"`
				Shuffle string `xml:"Shuffle"`
			} `xml:"Play_Mode"`
			Station string `xml:"Meta_Info>Station"`
			Artist  string `xml:"Meta_Info>Artist"`
			Album   string `xml:"Meta_Info>Album"`
			Song    string `xml:"Meta_Info>Song"`
			Track   string `xml:"Meta_Info>Track"`
		} `xml:"Play_Info"`
	} `xml:",any"`
}

// NowPlaying reads what source is playing; source "" means the current input.
func (c *Client) NowPlaying(ctx context.Context, source string) (*NowPlaying, error) {
	tag, err := c.resolveSource(ctx, source)
	if err != nil {
		return nil, err
	}
	if tag == "Tuner" {
		ti, err := c.TunerInfo(ctx)
		if err != nil {
			return nil, err
		}
		return &NowPlaying{Source: tag, Ready: ti.Ready, Tuner: ti}, nil
	}
	body, err := c.Get(ctx, "<"+tag+"><Play_Info>GetParam</Play_Info></"+tag+">")
	if err != nil {
		return nil, err
	}
	var r playInfoReply
	if err := unmarshal(body, &r); err != nil {
		return nil, err
	}
	in := r.Src.Info
	fix := strings.TrimSpace
	if tag == "NET_RADIO" {
		fix = func(s string) string { return repairText(strings.TrimSpace(s)) }
	}
	np := &NowPlaying{
		Source:   tag,
		Ready:    readyState(in.Availability),
		Playback: in.Playback,
		Station:  fix(in.Station),
		Artist:   fix(in.Artist),
		Album:    fix(in.Album),
		Song:     fix(in.Song),
	}
	if np.Song == "" {
		np.Song = fix(in.Track)
	}
	if in.PlayTime != nil {
		if n, err := strconv.Atoi(strings.TrimSpace(*in.PlayTime)); err == nil {
			np.PlayTime = &n
		}
	}
	if in.PlayMode != nil {
		sh := onOff(in.PlayMode.Shuffle)
		np.Shuffle = &sh
		np.Repeat = in.PlayMode.Repeat
	}
	return np, nil
}

// PlaybackAction is a Playback value.
type PlaybackAction string

const (
	ActionPlay    PlaybackAction = "Play"
	ActionPause   PlaybackAction = "Pause"
	ActionStop    PlaybackAction = "Stop"
	ActionSkipFwd PlaybackAction = "Skip Fwd"
	ActionSkipRev PlaybackAction = "Skip Rev"
)

// Playback sends a transport command to source ("" = current input). The
// tuner has no transport. [HA]
//
// An explicit source must be the current input: the receiver accepts
// commands for an inactive source and ignores them. On SERVER, Play is
// verified, because the receiver ignores Play after Stop.
func (c *Client) Playback(ctx context.Context, source string, a PlaybackAction) error {
	tag, err := c.activeSource(ctx, source)
	if err != nil {
		return err
	}
	if tag == "Tuner" {
		return errorf(KindUnsupported, "the tuner has no play/pause/skip; use tuner preset or tuner seek")
	}
	if _, err = c.Put(ctx, "<"+tag+"><Play_Control><Playback>"+string(a)+"</Playback></Play_Control></"+tag+">"); err != nil {
		return err
	}
	if a != ActionPlay || tag != "SERVER" || c.noWait {
		return nil
	}
	if err := c.sleep(ctx, playVerifyWait); err != nil {
		return err
	}
	np, err := c.NowPlaying(ctx, tag)
	if err != nil {
		return err
	}
	if !strings.EqualFold(np.Playback, "Play") {
		return errorf(KindUnsupported, "receiver ignored Play (state %s); after Stop on SERVER, select the track again with menu select", np.Playback)
	}
	return nil
}

// playVerifyWait outlasts the ~0.1 s in which Play_Info still shows the old state.
const playVerifyWait = 250 * time.Millisecond

// activeSource is resolveSource that also requires an explicit source to be
// the current input.
func (c *Client) activeSource(ctx context.Context, source string) (string, error) {
	in, err := c.Input(ctx)
	if err != nil {
		return "", err
	}
	cur, found := SourceTag(in)
	if source == "" {
		if !found {
			return "", errorf(KindUnsupported, "input %s has no playback controls", in)
		}
		return cur, nil
	}
	tag, err := NormalizeSource(source)
	if err != nil {
		return "", err
	}
	if tag != cur {
		return "", errorf(KindUnsupported, "input is %s, not %s; select it first (input set)", in, tag)
	}
	return tag, nil
}

// SetShuffle turns media-server shuffle on or off. [HA]
func (c *Client) SetShuffle(ctx context.Context, on bool) error {
	_, err := c.Put(ctx, "<SERVER><Play_Control><Play_Mode><Shuffle>"+onOffStr(on)+"</Shuffle></Play_Mode></Play_Control></SERVER>")
	return err
}

// SetRepeat sets media-server repeat: off, one or all. [HA]
func (c *Client) SetRepeat(ctx context.Context, mode string) error {
	var v string
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "off":
		v = "Off"
	case "one":
		v = "One"
	case "all":
		v = "All"
	default:
		return usageErr("repeat must be off, one or all, got %q", mode)
	}
	_, err := c.Put(ctx, "<SERVER><Play_Control><Play_Mode><Repeat>"+v+"</Repeat></Play_Mode></Play_Control></SERVER>")
	return err
}
