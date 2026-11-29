package cli

import (
	"context"

	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
	"github.com/spf13/cobra"
)

const sourceHelp = "source: netradio, server, spotify, airplay (default: the current input)"

func (a *app) playbackCmds() []*cobra.Command {
	mk := func(use, short string, act rn301.PlaybackAction) *cobra.Command {
		var src string
		c := a.leaf(use, short,
			short+` on the current input (NET RADIO, SERVER, Spotify or AirPlay),
or on --source, which must be the current input (the receiver ignores
commands for an inactive source). Sends Playback "`+string(act)+`". [HA]`,
			"  yamaha-np "+use+"\n  yamaha-np "+use+" --source spotify", cobra.NoArgs,
			func(ctx context.Context, c *rn301.Client, _ []string) (any, error) {
				return nil, c.Playback(ctx, src, act)
			})
		c.Flags().StringVar(&src, "source", "", sourceHelp)
		return c
	}

	var npSrc string
	np := a.leaf("nowplaying", "Show what is playing",
		`Show what the current input (or --source) is playing: playback state,
station / artist / album / song, play time, and for SERVER shuffle / repeat.
For the tuner the tuner state is under "tuner".`,
		"  yamaha-np nowplaying\n  yamaha-np nowplaying --source spotify", cobra.NoArgs,
		func(ctx context.Context, c *rn301.Client, _ []string) (any, error) { return c.NowPlaying(ctx, npSrc) })
	np.Flags().StringVar(&npSrc, "source", "", "source: netradio, server, spotify, airplay, tuner (default: the current input)")

	var swShuffle, swRepeat bool
	shuffle := a.leaf("shuffle <on|off>", "Turn media-server shuffle on or off",
		"Turn shuffle on or off. SERVER input only; --switch selects SERVER first. [HA]",
		"  yamaha-np shuffle on", cobra.ExactArgs(1),
		func(ctx context.Context, c *rn301.Client, argv []string) (any, error) {
			on, err := onOffArg(argv[0])
			if err != nil {
				return nil, err
			}
			if err := c.EnsureInput(ctx, "SERVER", swShuffle); err != nil {
				return nil, err
			}
			return nil, c.SetShuffle(ctx, on)
		})
	shuffle.Flags().BoolVar(&swShuffle, "switch", false, "switch the input to SERVER first instead of failing")

	repeat := a.leaf("repeat <off|one|all>", "Set media-server repeat",
		"Set repeat to off, one or all. SERVER input only; --switch selects SERVER first. [HA]",
		"  yamaha-np repeat all", cobra.ExactArgs(1),
		func(ctx context.Context, c *rn301.Client, argv []string) (any, error) {
			if err := c.EnsureInput(ctx, "SERVER", swRepeat); err != nil {
				return nil, err
			}
			return nil, c.SetRepeat(ctx, argv[0])
		})
	repeat.Flags().BoolVar(&swRepeat, "switch", false, "switch the input to SERVER first instead of failing")

	return []*cobra.Command{
		mk("play", "Start playback", rn301.ActionPlay),
		mk("pause", "Pause playback", rn301.ActionPause),
		mk("stop", "Stop playback", rn301.ActionStop),
		mk("next", "Skip to the next track", rn301.ActionSkipFwd),
		mk("prev", "Skip to the previous track", rn301.ActionSkipRev),
		np, shuffle, repeat,
	}
}

func onOffArg(s string) (bool, error) {
	switch s {
	case "on", "On", "ON":
		return true, nil
	case "off", "Off", "OFF":
		return false, nil
	}
	return false, &rn301.Error{Kind: rn301.KindUsage, Msg: "expected on or off, got " + s}
}
