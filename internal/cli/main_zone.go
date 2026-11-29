package cli

import (
	"context"
	"strings"

	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
	"github.com/spf13/cobra"
)

func (a *app) statusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show power, volume, mute and input",
		Long: `Read the main zone's basic status.

Output: {"power":"On|Standby","volume":0-100,"mute":bool,"input":"<Input_Sel>"}`,
		Example: "  yamaha-np status",
		Args:    args(cobra.NoArgs),
		RunE: a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
			st, err := c.Status(ctx)
			if err != nil {
				return err
			}
			return a.printJSON(st)
		}),
	}
}

func (a *app) powerCmd() *cobra.Command {
	on := &cobra.Command{
		Use:   "on",
		Short: "Turn the receiver on",
		Long: `Turn the receiver on. If it was in standby, wait 6 s so that the next
command is not ignored (skip with --no-wait). Does nothing if already on.
Network Standby must be On on the receiver for this to work.`,
		Example: "  yamaha-np power on",
		Args:    args(cobra.NoArgs),
		RunE: a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
			if err := c.PowerOn(ctx); err != nil {
				return err
			}
			return a.printOK()
		}),
	}
	standby := &cobra.Command{
		Use:     "standby",
		Aliases: []string{"off"},
		Short:   "Put the receiver into standby",
		Long:    "Put the receiver into standby.",
		Example: "  yamaha-np power standby",
		Args:    args(cobra.NoArgs),
		RunE: a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
			if err := c.Standby(ctx); err != nil {
				return err
			}
			return a.printOK()
		}),
	}
	get := &cobra.Command{
		Use:     "get",
		Short:   "Show the power state",
		Long:    `Show the power state: {"power":"On"} or {"power":"Standby"}.`,
		Example: "  yamaha-np power get",
		Args:    args(cobra.NoArgs),
		RunE: a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
			st, err := c.Status(ctx)
			if err != nil {
				return err
			}
			return a.printJSON(map[string]string{"power": st.Power})
		}),
	}
	return group("power", "Turn the receiver on or off", "Turn the receiver on, put it into standby, or read the power state.",
		"  yamaha-np power on\n  yamaha-np power standby\n  yamaha-np power get", on, standby, get)
}

func (a *app) volumeCmd() *cobra.Command {
	get := &cobra.Command{
		Use:     "get",
		Short:   "Show the volume",
		Long:    `Show the volume (0-100, not dB): {"volume":25}.`,
		Example: "  yamaha-np volume get",
		Args:    args(cobra.NoArgs),
		RunE: a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
			v, err := c.Volume(ctx)
			if err != nil {
				return err
			}
			return a.printJSON(map[string]int{"volume": v})
		}),
	}
	set := &cobra.Command{
		Use:     "set <0-100>",
		Short:   "Set the volume",
		Long:    "Set the volume to a plain integer from 0 to 100 (not dB).",
		Example: "  yamaha-np volume set 25",
		Args:    args(cobra.ExactArgs(1)),
		RunE: a.with(func(ctx context.Context, c *rn301.Client, argv []string) error {
			v, err := parseInt(argv[0], "volume")
			if err != nil {
				return err
			}
			if err := c.SetVolume(ctx, v); err != nil {
				return err
			}
			return a.printOK()
		}),
	}
	step := func(name string, sign int) *cobra.Command {
		var n int
		c := &cobra.Command{
			Use:     name,
			Short:   "Turn the volume " + name,
			Long:    `Turn the volume ` + name + ` by --step (default 1), clamped to 0-100. Prints {"ok":true,"volume":<new>}.`,
			Example: "  yamaha-np volume " + name + "\n  yamaha-np volume " + name + " --step 5",
			Args:    args(cobra.NoArgs),
			RunE: a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
				v, err := c.StepVolume(ctx, sign*n)
				if err != nil {
					return err
				}
				return a.printJSON(map[string]any{"ok": true, "volume": v})
			}),
		}
		c.Flags().IntVar(&n, "step", 1, "how much to change the volume")
		return c
	}
	return group("volume", "Read or change the volume", "Read or change the main zone volume (0-100).",
		"  yamaha-np volume get\n  yamaha-np volume set 25\n  yamaha-np volume up --step 2", get, set, step("up", 1), step("down", -1))
}

func (a *app) muteCmd() *cobra.Command {
	set := func(name string, on bool) *cobra.Command {
		return &cobra.Command{
			Use:     name,
			Short:   "Mute " + name,
			Long:    "Turn mute " + name + ". [HA]",
			Example: "  yamaha-np mute " + name,
			Args:    args(cobra.NoArgs),
			RunE: a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
				if err := c.SetMute(ctx, on); err != nil {
					return err
				}
				return a.printOK()
			}),
		}
	}
	get := &cobra.Command{
		Use:     "get",
		Short:   "Show whether the receiver is muted",
		Long:    `Show the mute state: {"mute":true|false}.`,
		Example: "  yamaha-np mute get",
		Args:    args(cobra.NoArgs),
		RunE: a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
			m, err := c.Mute(ctx)
			if err != nil {
				return err
			}
			return a.printJSON(map[string]bool{"mute": m})
		}),
	}
	return group("mute", "Mute or unmute", "Mute, unmute, or read the mute state. [HA]",
		"  yamaha-np mute on\n  yamaha-np mute off\n  yamaha-np mute get", set("on", true), set("off", false), get)
}

func (a *app) inputCmd() *cobra.Command {
	get := &cobra.Command{
		Use:     "get",
		Short:   "Show the selected input",
		Long:    `Show the selected input: {"input":"TUNER"}.`,
		Example: "  yamaha-np input get",
		Args:    args(cobra.NoArgs),
		RunE: a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
			in, err := c.Input(ctx)
			if err != nil {
				return err
			}
			return a.printJSON(map[string]string{"input": in})
		}),
	}
	set := &cobra.Command{
		Use:   "set <input>",
		Short: "Select an input",
		Long: `Select an input. Valid inputs: ` + strings.Join(rn301.Inputs, ", ") + `.
Case, spaces and underscores are ignored, so "net radio", netradio and
NET_RADIO all work (quote names that contain a space).

After a switch the command waits for the receiver to settle: 1 s for TUNER,
3 s for SERVER (skip with --no-wait). [HA] for SERVER, AirPlay, CD,
OPTICAL, COAXIAL and LINE1-3.`,
		Example: "  yamaha-np input set tuner\n  yamaha-np input set \"NET RADIO\"\n  yamaha-np input set netradio",
		Args:    args(cobra.ExactArgs(1)),
		RunE: a.with(func(ctx context.Context, c *rn301.Client, argv []string) error {
			if err := c.SetInput(ctx, argv[0]); err != nil {
				return err
			}
			return a.printOK()
		}),
	}
	return group("input", "Read or select the input", "Read or select the main zone input (source).",
		"  yamaha-np input get\n  yamaha-np input set spotify", get, set)
}
