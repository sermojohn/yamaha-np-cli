package rn301

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

const putOK = `<YAMAHA_AV rsp="PUT" RC="0"></YAMAHA_AV>`

func inputReply(input string) string {
	return ync("0", "<Main_Zone><Input><Input_Sel>"+input+"</Input_Sel></Input></Main_Zone>")
}

func standbyStatus(t *testing.T) string {
	return strings.Replace(fixture(t, "basic_status.xml"), "<Power>On</Power>", "<Power>Standby</Power>", 1)
}

func TestStatus(t *testing.T) {
	f := newFake(t)
	f.on("Basic_Status", 200, fixture(t, "basic_status.xml"))
	st, err := f.client().Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := Status{Power: "On", Volume: 25, Mute: false, Input: "SERVER"}
	if *st != want {
		t.Errorf("got %+v, want %+v", *st, want)
	}
	if b := f.requests()[0].Body; !strings.Contains(b, "<Main_Zone><Basic_Status>GetParam</Basic_Status></Main_Zone>") {
		t.Errorf("body %q", b)
	}
}

func TestPowerOnFromStandby(t *testing.T) {
	f := newFake(t)
	f.on("Basic_Status", 200, standbyStatus(t))
	f.on("<Power>On</Power>", 200, putOK)
	if err := f.client().PowerOn(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(f.bodies("<System><Power_Control><Power>On</Power></Power_Control></System>")); n != 1 {
		t.Errorf("power on PUTs = %d", n)
	}
	if got := f.sleeps(); !reflect.DeepEqual(got, []time.Duration{6 * time.Second}) {
		t.Errorf("slept %v, want [6s]", got)
	}
}

func TestPowerOnAlreadyOn(t *testing.T) {
	f := newFake(t)
	f.on("Basic_Status", 200, fixture(t, "basic_status.xml"))
	if err := f.client().PowerOn(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(f.requests()); n != 1 {
		t.Errorf("requests = %d, want only the status read", n)
	}
	if len(f.sleeps()) != 0 {
		t.Errorf("slept %v", f.sleeps())
	}
}

func TestStandby(t *testing.T) {
	f := newFake(t)
	f.on("Standby", 200, putOK)
	if err := f.client().Standby(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.bodies("<System><Power_Control><Power>Standby</Power></Power_Control></System>")) != 1 {
		t.Error("no standby PUT")
	}
}

func TestSetVolume(t *testing.T) {
	f := newFake(t)
	f.on("<Val>", 200, putOK)
	c := f.client()
	if err := c.SetVolume(context.Background(), 25); err != nil {
		t.Fatal(err)
	}
	if len(f.bodies("<Main_Zone><Volume><Lvl><Val>25</Val><Exp>0</Exp><Unit></Unit></Lvl></Volume></Main_Zone>")) != 1 {
		t.Errorf("bodies %v", f.requests())
	}
	for _, v := range []int{101, -1} {
		mustKind(t, c.SetVolume(context.Background(), v), KindUsage)
	}
	if n := len(f.requests()); n != 1 {
		t.Errorf("requests = %d, invalid values must not be sent", n)
	}
}

func TestVolume(t *testing.T) {
	f := newFake(t)
	f.on("<Lvl>GetParam", 200, fixture(t, "volume.xml"))
	v, err := f.client().Volume(context.Background())
	if err != nil || v != 25 {
		t.Errorf("got %d, %v", v, err)
	}
}

func TestStepVolume(t *testing.T) {
	for _, tc := range []struct{ cur, delta, want int }{{25, 3, 28}, {99, 5, 100}, {2, -5, 0}} {
		f := newFake(t)
		f.on("<Lvl>GetParam", 200, ync("0", "<Main_Zone><Volume><Lvl><Val>"+itoa(tc.cur)+"</Val><Exp>0</Exp><Unit></Unit></Lvl></Volume></Main_Zone>"))
		f.on("<Lvl><Val>", 200, putOK)
		got, err := f.client().StepVolume(context.Background(), tc.delta)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("%d%+d = %d, want %d", tc.cur, tc.delta, got, tc.want)
		}
		if len(f.bodies("<Lvl><Val>"+itoa(tc.want)+"</Val>")) != 1 {
			t.Errorf("no PUT of %d", tc.want)
		}
	}
}

func TestMute(t *testing.T) {
	f := newFake(t)
	f.on("Basic_Status", 200, fixture(t, "basic_status.xml"))
	f.on("<Mute>On</Mute>", 200, putOK)
	c := f.client()
	m, err := c.Mute(context.Background())
	if err != nil || m {
		t.Errorf("mute = %v, %v", m, err)
	}
	if err := c.SetMute(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if len(f.bodies("<Main_Zone><Volume><Mute>On</Mute></Volume></Main_Zone>")) != 1 {
		t.Error("no mute PUT")
	}
}

func TestNormalizeInput(t *testing.T) {
	cases := map[string]string{
		"net radio": "NET RADIO", "netradio": "NET RADIO", "NET_RADIO": "NET RADIO", "NET RADIO": "NET RADIO",
		"tuner": "TUNER", "spotify": "Spotify", "airplay": "AirPlay", "line2": "LINE2",
		"server": "SERVER", "Optical": "OPTICAL", "coaxial": "COAXIAL", "cd": "CD",
	}
	for in, want := range cases {
		got, err := NormalizeInput(in)
		if err != nil || got != want {
			t.Errorf("NormalizeInput(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	_, err := NormalizeInput("usb")
	e := mustKind(t, err, KindUsage)
	for _, in := range Inputs {
		if !strings.Contains(e.Msg, in) {
			t.Errorf("error %q does not list %q", e.Msg, in)
		}
	}
}

func TestSetInputSettle(t *testing.T) {
	for _, tc := range []struct {
		cur, to, put string
		slept        []time.Duration
	}{
		{"SERVER", "tuner", "TUNER", []time.Duration{time.Second}},
		{"TUNER", "server", "SERVER", []time.Duration{3 * time.Second}},
		{"TUNER", "spotify", "Spotify", nil},
		{"SERVER", "SERVER", "", nil},
	} {
		f := newFake(t)
		f.on("<Input_Sel>GetParam", 200, inputReply(tc.cur))
		f.on(`cmd="PUT"`, 200, putOK)
		if err := f.client().SetInput(context.Background(), tc.to); err != nil {
			t.Fatal(err)
		}
		puts := f.bodies(`cmd="PUT"`)
		if tc.put == "" {
			if len(puts) != 0 {
				t.Errorf("%s→%s: unexpected PUT %v", tc.cur, tc.to, puts)
			}
		} else if len(puts) != 1 || !strings.Contains(puts[0], "<Main_Zone><Input><Input_Sel>"+tc.put+"</Input_Sel></Input></Main_Zone>") {
			t.Errorf("%s→%s: PUTs %v", tc.cur, tc.to, puts)
		}
		if got := f.sleeps(); !reflect.DeepEqual(got, tc.slept) {
			t.Errorf("%s→%s: slept %v, want %v", tc.cur, tc.to, got, tc.slept)
		}
	}
}

func TestSetInputInvalid(t *testing.T) {
	f := newFake(t)
	mustKind(t, f.client().SetInput(context.Background(), "usb"), KindUsage)
	if len(f.requests()) != 0 {
		t.Error("sent requests for invalid input")
	}
}

func TestEnsureInput(t *testing.T) {
	f := newFake(t)
	f.on("<Input_Sel>GetParam", 200, inputReply("SERVER"))
	f.on(`cmd="PUT"`, 200, putOK)
	c := f.client()
	mustKind(t, c.EnsureInput(context.Background(), "TUNER", false), KindUnsupported)
	if len(f.bodies(`cmd="PUT"`)) != 0 {
		t.Error("switched without permission")
	}
	if err := c.EnsureInput(context.Background(), "TUNER", true); err != nil {
		t.Fatal(err)
	}
	if len(f.bodies("<Input_Sel>TUNER</Input_Sel>")) != 1 {
		t.Error("did not switch")
	}
	if err := c.EnsureInput(context.Background(), "server", false); err != nil {
		t.Errorf("already on SERVER: %v", err)
	}
}
