package rn301

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestTunerInfo(t *testing.T) {
	f := newFake(t)
	f.on("<Tuner><Play_Info>GetParam", 200, fixture(t, "tuner_play_info.xml"))
	got, err := f.client().TunerInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := TunerInfo{Ready: false, SearchMode: "Preset", Preset: 22, Band: "FM", Freq: 102.8, Unit: "MHz"}
	if *got != want {
		t.Errorf("got %+v\nwant %+v", *got, want)
	}
}

func TestTunerInfoTuning(t *testing.T) {
	f := newFake(t)
	f.on("<Tuner><Play_Info>GetParam", 200, fixture(t, "tuner_play_info_tuning.xml"))
	got, err := f.client().TunerInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.SearchMode != "Tuning" || got.Freq != 102.85 || !got.Tuned || !got.Stereo || !got.Ready || got.Seeking {
		t.Errorf("got %+v", *got)
	}
}

func TestTunerInfoSeeking(t *testing.T) {
	f := newFake(t)
	f.on("<Tuner><Play_Info>GetParam", 200, fixture(t, "tuner_play_info_seeking.xml"))
	got, err := f.client().TunerInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !got.Seeking || got.Freq != 0 {
		t.Errorf("got %+v, want seeking with no freq", *got)
	}
}

func TestTunerPresets(t *testing.T) {
	f := newFake(t)
	f.on("Preset_Sel_Item", 200, fixture(t, "tuner_presets.xml"))
	ps, err := f.client().TunerPresets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 39 {
		t.Fatalf("len = %d, want 39", len(ps))
	}
	if want := (Preset{1, "FM", 87.9, "MHz", ""}); ps[0] != want {
		t.Errorf("ps[0] = %+v", ps[0])
	}
	if want := (Preset{22, "FM", 102.8, "MHz", ""}); ps[21] != want {
		t.Errorf("ps[21] = %+v", ps[21])
	}
	if !strings.Contains(f.requests()[0].Body, "<Tuner><Play_Control><Preset><Preset_Sel_Item>GetParam</Preset_Sel_Item></Preset></Play_Control></Tuner>") {
		t.Error("wrong request")
	}
}

func TestSelectPreset(t *testing.T) {
	f := newFake(t)
	f.on("<Preset_Sel>", 200, putOK)
	c := f.client()
	if err := c.SelectPreset(context.Background(), 22); err != nil {
		t.Fatal(err)
	}
	if len(f.bodies("<Tuner><Play_Control><Preset><Preset_Sel>22</Preset_Sel></Preset></Play_Control></Tuner>")) != 1 {
		t.Error("no preset PUT")
	}
	for _, n := range []int{0, 40} {
		mustKind(t, c.SelectPreset(context.Background(), n), KindUsage)
	}
	if len(f.requests()) != 1 {
		t.Error("invalid presets were sent")
	}
}

func TestStepPreset(t *testing.T) {
	for _, tc := range []struct{ cur, dir, want int }{{22, 1, 23}, {39, 1, 1}, {1, -1, 39}} {
		f := newFake(t)
		info := strings.Replace(fixture(t, "tuner_play_info.xml"), "<Preset_Sel>22</Preset_Sel>", "<Preset_Sel>"+itoa(tc.cur)+"</Preset_Sel>", 1)
		f.on("<Tuner><Play_Info>GetParam", 200, info)
		f.on("Preset_Sel_Item", 200, fixture(t, "tuner_presets.xml"))
		f.on(`cmd="PUT"`, 200, putOK)
		got, err := f.client().StepPreset(context.Background(), tc.dir)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want || len(f.bodies("<Preset_Sel>"+itoa(tc.want)+"</Preset_Sel>")) != 1 {
			t.Errorf("from %d dir %d: got %d, want %d", tc.cur, tc.dir, got, tc.want)
		}
	}
}

func TestTuneFM(t *testing.T) {
	for _, tc := range []struct {
		mhz float64
		val string
	}{{102.5, "10250"}, {102.52, "10250"}, {102.53, "10255"}, {87.5, "8750"}, {108, "10800"}} {
		f := newFake(t)
		f.on("<FM><Val>", 200, putOK)
		if err := f.client().TuneFM(context.Background(), tc.mhz); err != nil {
			t.Fatal(err)
		}
		want := "<Tuner><Play_Control><Tuning><Freq><FM><Val>" + tc.val + "</Val><Exp>2</Exp><Unit>MHz</Unit></FM></Freq></Tuning></Play_Control></Tuner>"
		if len(f.bodies(want)) != 1 {
			t.Errorf("%v: bodies %v", tc.mhz, f.requests())
		}
	}
	f := newFake(t)
	for _, mhz := range []float64{87.4, 108.1} {
		mustKind(t, f.client().TuneFM(context.Background(), mhz), KindUsage)
	}
}

func TestNormalizeFM(t *testing.T) {
	for in, want := range map[float64]float64{102.5: 102.5, 102.52: 102.5, 102.53: 102.55, 87.5: 87.5, 108: 108} {
		if got, err := NormalizeFM(in); err != nil || got != want {
			t.Errorf("%v: got %v %v, want %v", in, got, err, want)
		}
	}
	for _, mhz := range []float64{87.4, 108.1} {
		_, err := NormalizeFM(mhz)
		mustKind(t, err, KindUsage)
	}
}

func TestSeekFM(t *testing.T) {
	f := newFake(t)
	f.on("Auto Up", 200, putOK)
	seeking, tuning := fixture(t, "tuner_play_info_seeking.xml"), fixture(t, "tuner_play_info_tuning.xml")
	f.seq("<Tuner><Play_Info>GetParam", ok(seeking), ok(seeking), ok(tuning))
	got, err := f.client().SeekFM(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if got.Freq != 102.85 {
		t.Errorf("freq = %v", got.Freq)
	}
	if len(f.bodies("<FM><Val>Auto Up</Val><Exp>2</Exp><Unit>MHz</Unit></FM>")) != 1 {
		t.Error("no seek PUT")
	}
	s := f.sleeps()
	if len(s) != 3 || s[0] != 250*time.Millisecond {
		t.Errorf("sleeps %v, want 3×250ms (one before each poll)", s)
	}
}

func TestSeekFMTimeout(t *testing.T) {
	f := newFake(t)
	f.on("Auto Down", 200, putOK)
	f.on("<Tuner><Play_Info>GetParam", 200, fixture(t, "tuner_play_info_seeking.xml"))
	_, err := f.client().SeekFM(context.Background(), false)
	mustKind(t, err, KindTimeout)
	if got := f.totalSlept(); got != 10*time.Second {
		t.Errorf("slept %v, want 10s", got)
	}
}

func TestStepFMDown(t *testing.T) {
	f := newFake(t)
	f.on(`cmd="PUT"`, 200, putOK)
	f.on("<Tuner><Play_Info>GetParam", 200, fixture(t, "tuner_play_info_tuning.xml"))
	info, err := f.client().StepFM(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.bodies("<FM><Val>Down</Val><Exp>2</Exp><Unit>MHz</Unit></FM>")) != 1 || info.Freq != 102.85 {
		t.Errorf("info %+v reqs %v", info, f.requests())
	}
}

func TestTunerConfig(t *testing.T) {
	f := newFake(t)
	f.on("<Tuner><Config>", 200, fixture(t, "tuner_config.xml"))
	cfg, err := f.client().TunerConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := TunerConfig{FMMin: 87.5, FMMax: 108, FMStep: 0.05, AMMin: 531, AMMax: 1611, AMStep: 9, RDS: true}
	if *cfg != want {
		t.Errorf("got %+v", *cfg)
	}
}
