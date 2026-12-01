package rn301

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The tuner methods that change state do not check or switch the input;
// call EnsureInput(ctx, "TUNER", …) first. The receiver accepts them on
// other inputs but nothing audible happens.

const (
	seekPoll  = 250 * time.Millisecond
	seekLimit = 10 * time.Second
	fmMin     = 8750 // ×0.01 MHz
	fmMax     = 10800
	fmStep    = 5
)

// TunerInfo is what the tuner is playing.
type TunerInfo struct {
	Ready          bool    `json:"ready"`
	SearchMode     string  `json:"search_mode"`
	Preset         int     `json:"preset,omitempty"`
	Band           string  `json:"band"`
	Freq           float64 `json:"freq,omitempty"`
	Unit           string  `json:"unit"`
	Seeking        bool    `json:"seeking,omitempty"`
	Tuned          bool    `json:"tuned"`
	Stereo         bool    `json:"stereo"`
	ProgramService string  `json:"program_service,omitempty"`
	ProgramType    string  `json:"program_type,omitempty"`
	RadioText      string  `json:"radio_text,omitempty"`
}

// Preset is one stored tuner preset.
type Preset struct {
	Preset int     `json:"preset"`
	Band   string  `json:"band"`
	Freq   float64 `json:"freq"`
	Unit   string  `json:"unit"`
	Name   string  `json:"name,omitempty"` // RDS station name, when the receiver stored one
}

// TunerConfig is the tuner's band ranges.
type TunerConfig struct {
	FMMin  float64 `json:"fm_min"`
	FMMax  float64 `json:"fm_max"`
	FMStep float64 `json:"fm_step"`
	AMMin  float64 `json:"am_min"`
	AMMax  float64 `json:"am_max"`
	AMStep float64 `json:"am_step"`
	RDS    bool    `json:"rds"`
}

type tunerPlayInfo struct {
	Info struct {
		Availability string `xml:"Feature_Availability"`
		SearchMode   string `xml:"Search_Mode"`
		Preset       string `xml:"Preset>Preset_Sel"`
		Band         string `xml:"Tuning>Band"`
		Current      numVal `xml:"Tuning>Freq>Current"`
		Tuned        string `xml:"Signal_Info>Tuned"`
		Stereo       string `xml:"Signal_Info>Stereo"`
		PTY          string `xml:"Meta_Info>Program_Type"`
		PS           string `xml:"Meta_Info>Program_Service"`
		RTA          string `xml:"Meta_Info>Radio_Text_A"`
		RTB          string `xml:"Meta_Info>Radio_Text_B"`
	} `xml:"Tuner>Play_Info"`
}

// TunerInfo reads the tuner's now-playing state.
func (c *Client) TunerInfo(ctx context.Context) (*TunerInfo, error) {
	body, err := c.Get(ctx, "<Tuner><Play_Info>GetParam</Play_Info></Tuner>")
	if err != nil {
		return nil, err
	}
	var r tunerPlayInfo
	if err := unmarshal(body, &r); err != nil {
		return nil, err
	}
	in := r.Info
	preset, _ := strconv.Atoi(strings.TrimSpace(in.Preset))
	ti := &TunerInfo{
		Ready:          readyState(in.Availability),
		SearchMode:     in.SearchMode,
		Preset:         preset,
		Band:           in.Band,
		Unit:           in.Current.Unit,
		Tuned:          assertNegate(in.Tuned),
		Stereo:         assertNegate(in.Stereo),
		ProgramService: strings.TrimSpace(in.PS),
		ProgramType:    strings.TrimSpace(in.PTY),
		RadioText:      strings.TrimSpace(in.RTA + " " + in.RTB),
	}
	if f, numeric := in.Current.value(); numeric {
		ti.Freq = f
	} else {
		ti.Seeking = true
		if ti.Unit == "" && ti.Band == "FM" {
			ti.Unit = "MHz"
		}
	}
	return ti, nil
}

var presetTitle = regexp.MustCompile(`^(\d+) : (FM|AM) ([\d.]+) (MHz|kHz)(?:\s+(.*))?$`)

// TunerPresets lists the stored presets.
func (c *Client) TunerPresets(ctx context.Context) ([]Preset, error) {
	body, err := c.Get(ctx, "<Tuner><Play_Control><Preset><Preset_Sel_Item>GetParam</Preset_Sel_Item></Preset></Play_Control></Tuner>")
	if err != nil {
		return nil, err
	}
	var r struct {
		Items struct {
			Any []struct {
				Param string `xml:"Param"`
				Title string `xml:"Title"`
			} `xml:",any"`
		} `xml:"Tuner>Play_Control>Preset>Preset_Sel_Item"`
	}
	if err := unmarshal(body, &r); err != nil {
		return nil, err
	}
	out := []Preset{}
	for _, it := range r.Items.Any {
		m := presetTitle.FindStringSubmatch(strings.TrimSpace(it.Title))
		if m == nil {
			continue // "No Preset" placeholder or unknown entry
		}
		n, err := strconv.Atoi(strings.TrimSpace(it.Param))
		if err != nil {
			n, _ = strconv.Atoi(m[1])
		}
		f, _ := strconv.ParseFloat(m[3], 64)
		out = append(out, Preset{Preset: n, Band: m[2], Freq: f, Unit: m[4], Name: strings.TrimSpace(m[5])})
	}
	return out, nil
}

// SelectPreset selects preset n (1–39).
func (c *Client) SelectPreset(ctx context.Context, n int) error {
	if n < 1 || n > 39 {
		return usageErr("preset must be 1-39, got %d", n)
	}
	_, err := c.Put(ctx, "<Tuner><Play_Control><Preset><Preset_Sel>"+itoa(n)+"</Preset_Sel></Preset></Play_Control></Tuner>")
	return err
}

// StepPreset selects the next (dir>0) or previous (dir<0) stored preset,
// wrapping around, and returns the preset selected.
func (c *Client) StepPreset(ctx context.Context, dir int) (int, error) {
	info, err := c.TunerInfo(ctx)
	if err != nil {
		return 0, err
	}
	ps, err := c.TunerPresets(ctx)
	if err != nil {
		return 0, err
	}
	if len(ps) == 0 {
		return 0, errorf(KindProtocol, "no presets stored")
	}
	idx := -1
	for i, p := range ps {
		if p.Preset == info.Preset {
			idx = i
		}
	}
	var next int
	switch {
	case idx < 0 && dir > 0:
		next = 0
	case idx < 0:
		next = len(ps) - 1
	case dir > 0:
		next = (idx + 1) % len(ps)
	default:
		next = (idx - 1 + len(ps)) % len(ps)
	}
	n := ps[next].Preset
	return n, c.SelectPreset(ctx, n)
}

func fmPut(val string) string {
	return "<Tuner><Play_Control><Tuning><Freq><FM><Val>" + val + "</Val><Exp>2</Exp><Unit>MHz</Unit></FM></Freq></Tuning></Play_Control></Tuner>"
}

// TuneFM tunes to an FM frequency in MHz, snapped to the nearest 0.05 MHz.
func (c *Client) TuneFM(ctx context.Context, mhz float64) error {
	v, err := fmValue(mhz)
	if err != nil {
		return err
	}
	_, err = c.Put(ctx, fmPut(itoa(v)))
	return err
}

// fmValue rounds mhz to the nearest 0.05 MHz step, in units of 0.01 MHz,
// and checks the FM range.
func fmValue(mhz float64) (int, error) {
	v := int(math.Round(mhz*100/fmStep)) * fmStep
	if v < fmMin || v > fmMax {
		return 0, usageErr("FM frequency must be 87.50-108.00 MHz, got %.2f", mhz)
	}
	return v, nil
}

// NormalizeFM rounds mhz to the nearest 0.05 MHz, as TuneFM does, and
// returns a usage error when it is outside 87.50-108.00 MHz.
func NormalizeFM(mhz float64) (float64, error) {
	v, err := fmValue(mhz)
	if err != nil {
		return 0, err
	}
	return float64(v) / 100, nil
}

// StepFM moves one 0.05 MHz step up or down and returns the new state.
// (Down is unverified on the R-N301.)
func (c *Client) StepFM(ctx context.Context, up bool) (*TunerInfo, error) {
	val := "Down"
	if up {
		val = "Up"
	}
	if _, err := c.Put(ctx, fmPut(val)); err != nil {
		return nil, err
	}
	return c.TunerInfo(ctx)
}

// SeekFM seeks to the next station with a signal and polls until the tuner
// reports a frequency again (up to 10 s).
func (c *Client) SeekFM(ctx context.Context, up bool) (*TunerInfo, error) {
	val := "Auto Down"
	if up {
		val = "Auto Up"
	}
	if _, err := c.Put(ctx, fmPut(val)); err != nil {
		return nil, err
	}
	if c.noWait {
		return c.TunerInfo(ctx)
	}
	for waited := time.Duration(0); waited < seekLimit; waited += seekPoll {
		if err := c.sleep(ctx, seekPoll); err != nil {
			return nil, err
		}
		info, err := c.TunerInfo(ctx)
		if err != nil {
			return nil, err
		}
		if !info.Seeking {
			return info, nil
		}
	}
	return nil, errorf(KindTimeout, "tuner still seeking after %s", seekLimit)
}

// TunerConfig reads the tuner's band ranges.
func (c *Client) TunerConfig(ctx context.Context) (*TunerConfig, error) {
	body, err := c.Get(ctx, "<Tuner><Config>GetParam</Config></Tuner>")
	if err != nil {
		return nil, err
	}
	var r struct {
		Cfg struct {
			RDS    string `xml:"RDS"`
			FMMin  numVal `xml:"Range_and_Step>FM>Min"`
			FMMax  numVal `xml:"Range_and_Step>FM>Max"`
			FMStep numVal `xml:"Range_and_Step>FM>Step"`
			AMMin  numVal `xml:"Range_and_Step>AM>Min"`
			AMMax  numVal `xml:"Range_and_Step>AM>Max"`
			AMStep numVal `xml:"Range_and_Step>AM>Step"`
		} `xml:"Tuner>Config"`
	}
	if err := unmarshal(body, &r); err != nil {
		return nil, err
	}
	v := func(n numVal) float64 { f, _ := n.value(); return f }
	return &TunerConfig{
		FMMin: v(r.Cfg.FMMin), FMMax: v(r.Cfg.FMMax), FMStep: v(r.Cfg.FMStep),
		AMMin: v(r.Cfg.AMMin), AMMax: v(r.Cfg.AMMax), AMStep: v(r.Cfg.AMStep),
		RDS: strings.EqualFold(r.Cfg.RDS, "Exist"),
	}, nil
}
