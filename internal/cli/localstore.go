package cli

import (
	"context"
	"strconv"
	"strings"

	"github.com/sermojohn/yamaha-np-cli/internal/config"
	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
	"github.com/spf13/cobra"
)

// localStoreCmd builds "tuner localstore": named FM frequencies kept in the
// config file, independent of the receiver's own presets.
func (a *app) localStoreCmd(withSwitch func(*cobra.Command) *cobra.Command, needTuner func(context.Context, *rn301.Client) error) *cobra.Command {
	list := &cobra.Command{
		Use: "list", Short: "List the stored frequencies",
		Long:    `Print the local store as {"localstore":[{"name","freq"}]} (freq in MHz). No receiver needed.`,
		Example: "  yamaha-np tuner localstore list", Args: args(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			cfg, err := a.config()
			if err != nil {
				return err
			}
			return a.printJSON(map[string][]config.LocalEntry{"localstore": cfg.LocalStore})
		},
	}

	add := &cobra.Command{
		Use: "add <name> [MHz]", Short: "Store an FM frequency under a name",
		Long: `Store an FM frequency (87.50-108.00 MHz, rounded to the nearest 0.05 MHz)
under a name, replacing the frequency if the name exists (names match
case-insensitively). Without MHz, the frequency the tuner is on now is stored
(this needs the receiver). Prints {"ok":true,"name":<name>,"freq":<MHz>,"replaced":<bool>}.`,
		Example: "  yamaha-np tuner localstore add 'ERA Sport' 101.8\n  yamaha-np tuner localstore add Melodia",
		Args:    args(cobra.RangeArgs(1, 2)),
		RunE: func(cmd *cobra.Command, argv []string) error {
			name := strings.TrimSpace(argv[0])
			if name == "" {
				return &rn301.Error{Kind: rn301.KindUsage, Msg: "name must not be empty"}
			}
			store := func(mhz float64) error {
				freq, err := rn301.NormalizeFM(mhz)
				if err != nil {
					return err
				}
				cfg, err := a.config()
				if err != nil {
					return err
				}
				replaced := cfg.SetLocal(name, freq)
				if err := a.saveConfig(); err != nil {
					return err
				}
				return a.printJSON(map[string]any{"ok": true, "name": name, "freq": freq, "replaced": replaced})
			}
			if len(argv) == 2 {
				mhz, err := parseMHz(argv[1])
				if err != nil {
					return err
				}
				return store(mhz)
			}
			return a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
				ti, err := c.TunerInfo(ctx)
				if err != nil {
					return err
				}
				if ti.Band != "FM" || ti.Seeking || ti.Freq == 0 {
					return &rn301.Error{Kind: rn301.KindUsage, Msg: "the tuner is not on an FM frequency; give the frequency: add <name> <MHz>"}
				}
				return store(ti.Freq)
			})(cmd, argv)
		},
	}

	remove := &cobra.Command{
		Use: "remove <name>", Aliases: []string{"rm"}, Short: "Delete a stored frequency",
		Long:    "Delete a stored frequency. No receiver needed.",
		Example: "  yamaha-np tuner localstore remove 'ERA Sport'", Args: args(cobra.ExactArgs(1)),
		RunE: func(_ *cobra.Command, argv []string) error {
			cfg, err := a.config()
			if err != nil {
				return err
			}
			if !cfg.RemoveLocal(argv[0]) {
				return unknownLocal(cfg, argv[0])
			}
			if err := a.saveConfig(); err != nil {
				return err
			}
			return a.printOK()
		},
	}

	tune := withSwitch(&cobra.Command{
		Use: "tune <name>", Short: "Tune to a stored frequency",
		Long: `Tune to a stored frequency by name, like "tuner freq <MHz>".
Prints {"ok":true,"name":<name>,"freq":<MHz>}.`,
		Example: "  yamaha-np tuner localstore tune 'era sport'\n  yamaha-np tuner localstore tune melodia --switch",
		Args:    args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, argv []string) error {
			// Look the name up before a receiver address is needed.
			cfg, err := a.config()
			if err != nil {
				return err
			}
			i := cfg.FindLocal(argv[0])
			if i < 0 {
				return unknownLocal(cfg, argv[0])
			}
			e := cfg.LocalStore[i]
			return a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
				if err := needTuner(ctx, c); err != nil {
					return err
				}
				if err := c.TuneFM(ctx, e.Freq); err != nil {
					return err
				}
				return a.printJSON(map[string]any{"ok": true, "name": e.Name, "freq": e.Freq})
			})(cmd, argv)
		},
	})

	return group("localstore", "Named FM frequencies saved in the config file",
		`Keep named FM frequencies in the config file and tune to them by name.
Unlike "tuner preset", these are not stored on the receiver and have no
limit on their number.`,
		"  yamaha-np tuner localstore add 'ERA Sport' 101.8\n  yamaha-np tuner localstore tune 'era sport'\n  yamaha-np tuner localstore list",
		list, add, remove, tune)
}

func parseMHz(s string) (float64, error) {
	mhz, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, &rn301.Error{Kind: rn301.KindUsage, Msg: "frequency must be a number in MHz, got " + strconv.Quote(s)}
	}
	return mhz, nil
}

func unknownLocal(cfg *config.Config, name string) error {
	msg := "no stored frequency " + strconv.Quote(name)
	if names := cfg.LocalNames(); len(names) > 0 {
		msg += "; stored: " + strings.Join(names, ", ")
	} else {
		msg += `; add one with "tuner localstore add <name> <MHz>"`
	}
	return &rn301.Error{Kind: rn301.KindUsage, Msg: msg}
}
