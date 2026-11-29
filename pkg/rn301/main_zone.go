package rn301

import (
	"context"
	"strconv"
	"strings"
	"time"
)

const (
	powerOnWait     = 6 * time.Second // only timing proven reliable on the R-N301
	tunerSettleWait = 1 * time.Second // tuner ignores presets ~0.7 s after switching
	serverSettle    = 3 * time.Second // renderer needs time before taking a URL
)

// Inputs lists the receiver's Input_Sel values.
var Inputs = []string{"TUNER", "NET RADIO", "Spotify", "SERVER", "AirPlay", "CD", "OPTICAL", "COAXIAL", "LINE1", "LINE2", "LINE3"}

// Status is the main zone's basic status.
type Status struct {
	Power  string `json:"power"`
	Volume int    `json:"volume"`
	Mute   bool   `json:"mute"`
	Input  string `json:"input"`
}

type basicStatusReply struct {
	Status struct {
		Power  string `xml:"Power_Control>Power"`
		Volume numVal `xml:"Volume>Lvl"`
		Mute   string `xml:"Volume>Mute"`
		Input  string `xml:"Input>Input_Sel"`
	} `xml:"Main_Zone>Basic_Status"`
}

// Status reads power, volume, mute and input.
func (c *Client) Status(ctx context.Context) (*Status, error) {
	body, err := c.Get(ctx, "<Main_Zone><Basic_Status>GetParam</Basic_Status></Main_Zone>")
	if err != nil {
		return nil, err
	}
	var r basicStatusReply
	if err := unmarshal(body, &r); err != nil {
		return nil, err
	}
	vol, _ := strconv.Atoi(strings.TrimSpace(r.Status.Volume.Val))
	return &Status{
		Power:  r.Status.Power,
		Volume: vol,
		Mute:   onOff(r.Status.Mute),
		Input:  r.Status.Input,
	}, nil
}

// PowerOn turns the receiver on. If it was in standby it then waits 6 s so
// that following commands are not ignored; if it was already on it does
// nothing.
func (c *Client) PowerOn(ctx context.Context) error {
	st, err := c.Status(ctx)
	if err != nil {
		return err
	}
	if strings.EqualFold(st.Power, "On") {
		return nil
	}
	if _, err := c.Put(ctx, "<System><Power_Control><Power>On</Power></Power_Control></System>"); err != nil {
		return err
	}
	return c.sleep(ctx, powerOnWait)
}

// Standby puts the receiver into standby.
func (c *Client) Standby(ctx context.Context) error {
	_, err := c.Put(ctx, "<System><Power_Control><Power>Standby</Power></Power_Control></System>")
	return err
}

// Volume reads the volume (0–100).
func (c *Client) Volume(ctx context.Context) (int, error) {
	body, err := c.Get(ctx, "<Main_Zone><Volume><Lvl>GetParam</Lvl></Volume></Main_Zone>")
	if err != nil {
		return 0, err
	}
	var r struct {
		Lvl numVal `xml:"Main_Zone>Volume>Lvl"`
	}
	if err := unmarshal(body, &r); err != nil {
		return 0, err
	}
	v, err := strconv.Atoi(strings.TrimSpace(r.Lvl.Val))
	if err != nil {
		return 0, errorf(KindProtocol, "unexpected volume %q", r.Lvl.Val)
	}
	return v, nil
}

// SetVolume sets the volume, 0–100 (plain integer, not dB).
func (c *Client) SetVolume(ctx context.Context, v int) error {
	if v < 0 || v > 100 {
		return usageErr("volume must be 0-100, got %d", v)
	}
	_, err := c.Put(ctx, "<Main_Zone><Volume><Lvl><Val>"+itoa(v)+"</Val><Exp>0</Exp><Unit></Unit></Lvl></Volume></Main_Zone>")
	return err
}

// StepVolume changes the volume by delta, clamped to 0–100, and returns the
// new value.
func (c *Client) StepVolume(ctx context.Context, delta int) (int, error) {
	cur, err := c.Volume(ctx)
	if err != nil {
		return 0, err
	}
	v := min(max(cur+delta, 0), 100)
	return v, c.SetVolume(ctx, v)
}

// Mute reports whether the main zone is muted. [HA]
func (c *Client) Mute(ctx context.Context) (bool, error) {
	st, err := c.Status(ctx)
	if err != nil {
		return false, err
	}
	return st.Mute, nil
}

// SetMute mutes or unmutes. [HA]
func (c *Client) SetMute(ctx context.Context, on bool) error {
	_, err := c.Put(ctx, "<Main_Zone><Volume><Mute>"+onOffStr(on)+"</Mute></Volume></Main_Zone>")
	return err
}

// Input reads the selected input (an Input_Sel value).
func (c *Client) Input(ctx context.Context) (string, error) {
	body, err := c.Get(ctx, "<Main_Zone><Input><Input_Sel>GetParam</Input_Sel></Input></Main_Zone>")
	if err != nil {
		return "", err
	}
	var r struct {
		Input string `xml:"Main_Zone>Input>Input_Sel"`
	}
	if err := unmarshal(body, &r); err != nil {
		return "", err
	}
	return r.Input, nil
}

// NormalizeInput maps a user-typed input name to the receiver's value,
// ignoring case, spaces and underscores ("net radio", "NET_RADIO" → "NET RADIO").
func NormalizeInput(s string) (string, error) {
	key := inputKey(s)
	for _, in := range Inputs {
		if inputKey(in) == key {
			return in, nil
		}
	}
	return "", usageErr("unknown input %q; valid inputs: %s", s, strings.Join(Inputs, ", "))
}

func inputKey(s string) string {
	s = strings.ToUpper(s)
	return strings.NewReplacer(" ", "", "_", "", "-", "").Replace(s)
}

// SetInput selects an input. If the input changed, it waits for the
// receiver to settle: 1 s for TUNER, 3 s for SERVER. Selecting the current
// input sends nothing.
func (c *Client) SetInput(ctx context.Context, input string) error {
	in, err := NormalizeInput(input)
	if err != nil {
		return err
	}
	cur, err := c.Input(ctx)
	if err != nil {
		return err
	}
	if cur == in {
		return nil
	}
	if _, err := c.Put(ctx, "<Main_Zone><Input><Input_Sel>"+escape(in)+"</Input_Sel></Input></Main_Zone>"); err != nil {
		return err
	}
	switch in {
	case "TUNER":
		return c.sleep(ctx, tunerSettleWait)
	case "SERVER":
		return c.sleep(ctx, serverSettle)
	}
	return nil
}

// EnsureInput checks that input is selected. If not, it switches (with the
// settle wait) when switchIfNeeded, else returns KindUnsupported.
func (c *Client) EnsureInput(ctx context.Context, input string, switchIfNeeded bool) error {
	in, err := NormalizeInput(input)
	if err != nil {
		return err
	}
	cur, err := c.Input(ctx)
	if err != nil {
		return err
	}
	if cur == in {
		return nil
	}
	if !switchIfNeeded {
		return errorf(KindUnsupported, "input is %s, need %s (use --switch to change it)", cur, in)
	}
	return c.SetInput(ctx, in)
}
