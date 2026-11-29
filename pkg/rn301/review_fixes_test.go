package rn301

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Final review: Important 1 — menu list waits for Ready.
func TestMenuListWaitsReady(t *testing.T) {
	f := newFake(t)
	f.seq(netListGet, ok(fixture(t, "netradio_list_busy.xml")), ok(fixture(t, "netradio_list_info.xml")))
	p, err := f.client().MenuList(context.Background(), "netradio")
	if err != nil || p.Status != "Ready" {
		t.Fatalf("%+v %v", p, err)
	}
}

// Final review: Important 2 — an explicit source must be the current input for PUTs.
func TestPlaybackExplicitSourceMustBeCurrent(t *testing.T) {
	f := newFake(t)
	f.on("<Input_Sel>GetParam", 200, inputReply("TUNER"))
	f.on(`cmd="PUT"`, 200, putOK)
	mustKind(t, f.client().Playback(context.Background(), "spotify", ActionPause), KindUnsupported)
	if len(f.bodies(`cmd="PUT"`)) != 0 {
		t.Error("PUT sent to an inactive source")
	}
}

func TestMenuPutExplicitSourceMustBeCurrent(t *testing.T) {
	f := newFake(t)
	f.on("<Input_Sel>GetParam", 200, inputReply("TUNER"))
	f.on("<SERVER><List_Info>GetParam", 200, fixture(t, "server_list_info.xml"))
	f.on(`cmd="PUT"`, 200, putOK)
	c := f.client()
	_, err := c.MenuOpen(context.Background(), "server", 2)
	mustKind(t, err, KindUnsupported)
	_, err = c.MenuBack(context.Background(), "server")
	mustKind(t, err, KindUnsupported)
	if len(f.bodies(`cmd="PUT"`)) != 0 {
		t.Error("PUT sent to an inactive menu")
	}
	if _, err := c.MenuList(context.Background(), "server"); err != nil {
		t.Errorf("reading an inactive menu should work: %v", err)
	}
}

// Final review: Important 3 — Play on SERVER that the receiver ignores is an error.
func TestPlayServerVerified(t *testing.T) {
	stopped := strings.Replace(fixture(t, "server_play_info.xml"), "<Playback_Info>Play</Playback_Info>", "<Playback_Info>Stop</Playback_Info>", 1)
	f := newFake(t)
	f.on("<Input_Sel>GetParam", 200, inputReply("SERVER"))
	f.on(`cmd="PUT"`, 200, putOK)
	f.on("<SERVER><Play_Info>GetParam", 200, stopped)
	mustKind(t, f.client().Playback(context.Background(), "", ActionPlay), KindUnsupported)

	f2 := newFake(t)
	f2.on("<Input_Sel>GetParam", 200, inputReply("SERVER"))
	f2.on(`cmd="PUT"`, 200, putOK)
	f2.on("<SERVER><Play_Info>GetParam", 200, fixture(t, "server_play_info.xml"))
	if err := f2.client().Playback(context.Background(), "", ActionPlay); err != nil {
		t.Errorf("playing: %v", err)
	}
}

// Final review: Important 4 — presets with an RDS name are kept.
func TestTunerPresetsWithName(t *testing.T) {
	f := newFake(t)
	named := strings.Replace(fixture(t, "tuner_presets.xml"), "<Title>5 : FM 90.40 MHz</Title>", "<Title>5 : FM 90.40 MHz KISS</Title>", 1)
	f.on("Preset_Sel_Item", 200, named)
	ps, err := f.client().TunerPresets(context.Background())
	if err != nil || len(ps) != 39 {
		t.Fatalf("%d presets, %v", len(ps), err)
	}
	if want := (Preset{Preset: 5, Band: "FM", Freq: 90.4, Unit: "MHz", Name: "KISS"}); ps[4] != want {
		t.Errorf("ps[4] = %+v", ps[4])
	}
}

// Final review: Important 5 — menu PUTs wait one poll before reading the result.
func TestMenuOpenSleepsBeforeReading(t *testing.T) {
	f := newFake(t)
	f.on(netListGet, 200, fixture(t, "netradio_list_page2.xml"))
	f.on("<Input_Sel>GetParam", 200, inputReply("NET RADIO"))
	f.on(`cmd="PUT"`, 200, putOK)
	if _, err := f.client().MenuOpen(context.Background(), "netradio", 1); err != nil {
		t.Fatal(err)
	}
	if got := f.sleeps(); !reflect.DeepEqual(got, []time.Duration{250 * time.Millisecond}) {
		t.Errorf("sleeps %v, want one 250ms before the post-PUT read", got)
	}
}
