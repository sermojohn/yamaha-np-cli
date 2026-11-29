package rn301

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestNowPlayingServer(t *testing.T) {
	f := newFake(t)
	f.on("<SERVER><Play_Info>GetParam", 200, fixture(t, "server_play_info.xml"))
	np, err := f.client().NowPlaying(context.Background(), "server")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(np)
	want := `{"source":"SERVER","ready":true,"playback":"Play","song":"THE EAGLES - HOTEL CALIFORNIA (ADALT)","play_time":731,"shuffle":false,"repeat":"Off"}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

func TestNowPlayingSpotify(t *testing.T) {
	f := newFake(t)
	reply := strings.Replace(fixture(t, "spotify_play_info.xml"), "<Track></Track>", "<Track>Song Two</Track>", 1)
	f.on("<Spotify><Play_Info>GetParam", 200, reply)
	np, err := f.client().NowPlaying(context.Background(), "Spotify")
	if err != nil {
		t.Fatal(err)
	}
	if np.Song != "Song Two" || np.Source != "Spotify" || np.Ready || np.PlayTime != nil || np.Shuffle != nil {
		t.Errorf("got %+v", np)
	}
}

func TestNowPlayingCurrentInput(t *testing.T) {
	f := newFake(t)
	f.on("<Input_Sel>GetParam", 200, inputReply("SERVER"))
	f.on("<SERVER><Play_Info>GetParam", 200, fixture(t, "server_play_info.xml"))
	np, err := f.client().NowPlaying(context.Background(), "")
	if err != nil || np.Source != "SERVER" {
		t.Fatalf("%+v %v", np, err)
	}
}

func TestNowPlayingTuner(t *testing.T) {
	f := newFake(t)
	f.on("<Tuner><Play_Info>GetParam", 200, fixture(t, "tuner_play_info.xml"))
	np, err := f.client().NowPlaying(context.Background(), "tuner")
	if err != nil {
		t.Fatal(err)
	}
	if np.Source != "Tuner" || np.Tuner == nil || np.Tuner.Preset != 22 {
		t.Errorf("got %+v", np)
	}
}

func TestNowPlayingNetRadioRepairsText(t *testing.T) {
	f := newFake(t)
	reply := strings.Replace(fixture(t, "netradio_play_info.xml"), "<Station></Station>", "<Station>Raadio PÃ¤ev</Station>", 1)
	reply = strings.Replace(reply, "<Song></Song>", "<Song>Rock &amp;amp; Roll</Song>", 1)
	f.on("<NET_RADIO><Play_Info>GetParam", 200, reply)
	np, err := f.client().NowPlaying(context.Background(), "netradio")
	if err != nil {
		t.Fatal(err)
	}
	if np.Station != "Raadio Päev" || np.Song != "Rock & Roll" {
		t.Errorf("station %q song %q", np.Station, np.Song)
	}
}

func TestPlayback(t *testing.T) {
	f := newFake(t)
	f.on(`cmd="PUT"`, 200, putOK)
	f.seq("<Input_Sel>GetParam", ok(inputReply("NET RADIO")), ok(inputReply("Spotify")))
	c := f.client()
	if err := c.Playback(context.Background(), "NET_RADIO", ActionPlay); err != nil {
		t.Fatal(err)
	}
	if len(f.bodies("<NET_RADIO><Play_Control><Playback>Play</Playback></Play_Control></NET_RADIO>")) != 1 {
		t.Error("no NET_RADIO play")
	}
	if err := c.Playback(context.Background(), "spotify", ActionSkipFwd); err != nil {
		t.Fatal(err)
	}
	if len(f.bodies("<Spotify><Play_Control><Playback>Skip Fwd</Playback></Play_Control></Spotify>")) != 1 {
		t.Error("no Spotify skip")
	}
	mustKind(t, c.Playback(context.Background(), "tuner", ActionPlay), KindUnsupported)
	if n := len(f.bodies(`cmd="PUT"`)); n != 2 {
		t.Errorf("PUTs = %d", n)
	}
}

func TestPlaybackCurrentInput(t *testing.T) {
	f := newFake(t)
	f.on("<Input_Sel>GetParam", 200, inputReply("SERVER"))
	f.on(`cmd="PUT"`, 200, putOK)
	if err := f.client().Playback(context.Background(), "", ActionPause); err != nil {
		t.Fatal(err)
	}
	if len(f.bodies("<SERVER><Play_Control><Playback>Pause</Playback></Play_Control></SERVER>")) != 1 {
		t.Error("no SERVER pause")
	}
}

func TestShuffleRepeat(t *testing.T) {
	f := newFake(t)
	f.on(`cmd="PUT"`, 200, putOK)
	c := f.client()
	if err := c.SetShuffle(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if err := c.SetRepeat(context.Background(), "all"); err != nil {
		t.Fatal(err)
	}
	if len(f.bodies("<SERVER><Play_Control><Play_Mode><Shuffle>On</Shuffle></Play_Mode></Play_Control></SERVER>")) != 1 {
		t.Error("no shuffle")
	}
	if len(f.bodies("<SERVER><Play_Control><Play_Mode><Repeat>All</Repeat></Play_Mode></Play_Control></SERVER>")) != 1 {
		t.Error("no repeat")
	}
	mustKind(t, c.SetRepeat(context.Background(), "x"), KindUsage)
}

func TestNormalizeSource(t *testing.T) {
	for in, want := range map[string]string{"netradio": "NET_RADIO", "NET RADIO": "NET_RADIO", "server": "SERVER", "tuner": "Tuner", "airplay": "AirPlay", "Spotify": "Spotify"} {
		if got, err := NormalizeSource(in); err != nil || got != want {
			t.Errorf("%q → %q %v, want %q", in, got, err, want)
		}
	}
	_, err := NormalizeSource("cd")
	mustKind(t, err, KindUsage)
}
