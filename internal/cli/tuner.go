package cli

import (
	"context"
	"strconv"
	"strings"

	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
	"github.com/spf13/cobra"
)

// leaf builds a command whose fn result is printed as JSON; a nil result
// prints {"ok":true}.
func (a *app) leaf(use, short, long, example string, v cobra.PositionalArgs, fn func(ctx context.Context, c *rn301.Client, argv []string) (any, error)) *cobra.Command {
	return &cobra.Command{
		Use: use, Short: short, Long: long, Example: example, Args: args(v),
		RunE: a.with(func(ctx context.Context, c *rn301.Client, argv []string) error {
			res, err := fn(ctx, c, argv)
			if err != nil {
				return err
			}
			if res == nil {
				return a.printOK()
			}
			return a.printJSON(res)
		}),
	}
}

// direction parses up/down.
func direction(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "up":
		return true, nil
	case "down":
		return false, nil
	}
	return false, &rn301.Error{Kind: rn301.KindUsage, Msg: "direction must be up or down, got " + strconv.Quote(s)}
}

const switchHelp = "switch the input to TUNER first (with the 1 s settle wait) instead of failing"

func (a *app) tunerCmd() *cobra.Command {
	var sw bool
	needTuner := func(ctx context.Context, c *rn301.Client) error { return c.EnsureInput(ctx, "TUNER", sw) }
	withSwitch := func(c *cobra.Command) *cobra.Command {
		c.Flags().BoolVar(&sw, "switch", false, switchHelp)
		c.Long += "\n\nThe input must be TUNER, otherwise the command fails with\nunsupported_on_input; --switch selects TUNER first."
		return c
	}

	info := a.leaf("info", "Show what the tuner is playing",
		`Show the tuner state: search mode (Preset or Tuning), preset, band,
frequency, signal (tuned, stereo) and RDS program service / text. While a
seek runs, "seeking" is true and there is no frequency.`,
		"  yamaha-np tuner info", cobra.NoArgs,
		func(ctx context.Context, c *rn301.Client, _ []string) (any, error) { return c.TunerInfo(ctx) })

	presets := a.leaf("presets", "List the stored presets",
		`List the stored presets as [{"preset":1,"band":"FM","freq":87.9,"unit":"MHz"}, …].`,
		"  yamaha-np tuner presets", cobra.NoArgs,
		func(ctx context.Context, c *rn301.Client, _ []string) (any, error) { return c.TunerPresets(ctx) })

	config := a.leaf("config", "Show the tuner's band ranges",
		"Show the FM and AM ranges and steps, and whether RDS exists.",
		"  yamaha-np tuner config", cobra.NoArgs,
		func(ctx context.Context, c *rn301.Client, _ []string) (any, error) { return c.TunerConfig(ctx) })

	preset := withSwitch(a.leaf("preset <1-39|next|prev>", "Select a preset",
		`Select a stored preset by number (1-39), or the next / previous stored
preset (wrapping around). Prints {"ok":true,"preset":<n>}.`,
		"  yamaha-np tuner preset 22\n  yamaha-np tuner preset next\n  yamaha-np tuner preset 1 --switch", cobra.ExactArgs(1),
		func(ctx context.Context, c *rn301.Client, argv []string) (any, error) {
			if err := needTuner(ctx, c); err != nil {
				return nil, err
			}
			var n int
			var err error
			switch strings.ToLower(argv[0]) {
			case "next":
				n, err = c.StepPreset(ctx, 1)
			case "prev", "previous":
				n, err = c.StepPreset(ctx, -1)
			default:
				if n, err = parseInt(argv[0], "preset"); err == nil {
					err = c.SelectPreset(ctx, n)
				}
			}
			if err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "preset": n}, nil
		}))

	freq := withSwitch(a.leaf("freq <MHz>", "Tune to an FM frequency",
		"Tune to an FM frequency in MHz, 87.50-108.00, rounded to the nearest 0.05 MHz.",
		"  yamaha-np tuner freq 102.5", cobra.ExactArgs(1),
		func(ctx context.Context, c *rn301.Client, argv []string) (any, error) {
			mhz, err := parseMHz(argv[0])
			if err != nil {
				return nil, err
			}
			if err := needTuner(ctx, c); err != nil {
				return nil, err
			}
			return nil, c.TuneFM(ctx, mhz)
		}))

	step := withSwitch(a.leaf("step <up|down>", "Step the frequency by 0.05 MHz",
		`Move the FM frequency one step (0.05 MHz) up or down. Prints
{"ok":true,"tuner":<tuner info>}. "down" is unverified on the R-N301.`,
		"  yamaha-np tuner step up", cobra.ExactArgs(1),
		func(ctx context.Context, c *rn301.Client, argv []string) (any, error) {
			up, err := direction(argv[0])
			if err != nil {
				return nil, err
			}
			if err := needTuner(ctx, c); err != nil {
				return nil, err
			}
			ti, err := c.StepFM(ctx, up)
			if err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "tuner": ti}, nil
		}))

	seek := withSwitch(a.leaf("seek <up|down>", "Seek to the next station with a signal",
		`Seek up or down to the next FM station with a signal and wait (up to 10 s)
until the tuner reports the frequency. Prints {"ok":true,"tuner":<tuner info>}.`,
		"  yamaha-np tuner seek up", cobra.ExactArgs(1),
		func(ctx context.Context, c *rn301.Client, argv []string) (any, error) {
			up, err := direction(argv[0])
			if err != nil {
				return nil, err
			}
			if err := needTuner(ctx, c); err != nil {
				return nil, err
			}
			ti, err := c.SeekFM(ctx, up)
			if err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "tuner": ti}, nil
		}))

	localstore := a.localStoreCmd(withSwitch, needTuner)

	return group("tuner", "FM/AM tuner: presets, frequency, seek",
		`Read the tuner state and presets, select presets, tune, step and seek (FM),
and tune to named frequencies kept in the config file (localstore).`,
		"  yamaha-np tuner info\n  yamaha-np tuner preset 22\n  yamaha-np tuner seek up\n  yamaha-np tuner localstore tune 'era sport'",
		info, presets, config, preset, freq, step, seek, localstore)
}
