package cli

import (
	"context"
	"strconv"
	"strings"

	"github.com/sermojohn/yamaha-np-cli/internal/config"
	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
	"github.com/spf13/cobra"
)

// streamCmd builds "stream": play URLs through the receiver's UPnP renderer
// and keep named stations (stream URLs) in the config file.
func (a *app) streamCmd() *cobra.Command {
	var title string
	play := &cobra.Command{
		Use: "play <URL|name>", Short: "Play a stream URL or a saved station",
		Long: `Play an MP3 or WMA stream through the receiver's UPnP renderer
(port 8080). The argument is a URL if it contains "://", otherwise the name
of a saved station (see "stream add"; names match case-insensitively).

The command powers the receiver on if needed (6 s wait), switches the input
to SERVER (3 s wait), hands over the URL, plays it and waits up to 15 s for
the state PLAYING. Prints the stream state.

The URL must be plain http:// (the receiver cannot do HTTPS; for an https
stream, or one that redirects to https, use "stream relay") and the format
MP3, WMA or LPCM (no AAC). Quote the URL in the shell. --title is shown on
the receiver as the song name; it defaults to the station name, or "Stream"
for a URL.`,
		Example: "  yamaha-np stream play 'http://antares.dribbcast.com/proxy/kiss961?mp=/stream' --title 'KISS FM 96.1'\n" +
			"  yamaha-np stream play 'kiss fm'",
		Args: args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, argv []string) error {
			url, name := argv[0], "Stream"
			if !strings.Contains(url, "://") {
				// Look the station up before a receiver address is needed.
				cfg, err := a.config()
				if err != nil {
					return err
				}
				i := cfg.Find(argv[0])
				if i < 0 {
					return unknownStation(cfg, argv[0])
				}
				url, name = cfg.Stations[i].URL, cfg.Stations[i].Name
			}
			if cmd.Flags().Changed("title") {
				name = title
			}
			return a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
				st, err := c.PlayStream(ctx, url, name)
				if err != nil {
					return err
				}
				return a.printJSON(st)
			})(cmd, argv)
		},
	}
	play.Flags().StringVar(&title, "title", "", `title shown on the receiver (default the station name, or "Stream")`)

	stop := a.leaf("stop", "Stop the stream", "Stop the UPnP renderer.", "  yamaha-np stream stop", cobra.NoArgs,
		func(ctx context.Context, c *rn301.Client, _ []string) (any, error) { return nil, c.StopStream(ctx) })

	state := a.leaf("state", "Show the stream state",
		`Show the renderer's transport state (PLAYING, STOPPED, TRANSITIONING,
NO_MEDIA_PRESENT) and the current URL and title.`,
		"  yamaha-np stream state", cobra.NoArgs,
		func(ctx context.Context, c *rn301.Client, _ []string) (any, error) { return c.StreamState(ctx) })

	list := &cobra.Command{
		Use: "list", Short: "List the saved stations",
		Long:    `Print the saved stations as {"stations":[{"name","url"}]}. No receiver needed.`,
		Example: "  yamaha-np stream list", Args: args(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			cfg, err := a.config()
			if err != nil {
				return err
			}
			return a.printJSON(map[string][]config.Station{"stations": cfg.Stations})
		},
	}

	add := &cobra.Command{
		Use: "add <name> <URL>", Short: "Save a station",
		Long: `Save a stream URL under a name, replacing the URL if the name exists
(names match case-insensitively). The URL must be plain http://, as for
"stream play". The name must not contain "://". Prints
{"ok":true,"replaced":<bool>}. No receiver needed.`,
		Example: "  yamaha-np stream add 'KISS FM' 'http://antares.dribbcast.com/proxy/kiss961?mp=/stream'",
		Args:    args(cobra.ExactArgs(2)),
		RunE: func(_ *cobra.Command, argv []string) error {
			name, url := strings.TrimSpace(argv[0]), strings.TrimSpace(argv[1])
			if name == "" {
				return &rn301.Error{Kind: rn301.KindUsage, Msg: "station name must not be empty"}
			}
			if strings.Contains(name, "://") {
				return &rn301.Error{Kind: rn301.KindUsage, Msg: `station name must not contain "://"`}
			}
			if err := rn301.CheckStreamURL(url); err != nil {
				return err
			}
			cfg, err := a.config()
			if err != nil {
				return err
			}
			replaced := cfg.SetStation(name, url)
			if err := a.saveConfig(); err != nil {
				return err
			}
			return a.printJSON(map[string]bool{"ok": true, "replaced": replaced})
		},
	}

	remove := &cobra.Command{
		Use: "remove <name>", Aliases: []string{"rm"}, Short: "Delete a saved station",
		Long:    "Delete a saved station. No receiver needed.",
		Example: "  yamaha-np stream remove 'KISS FM'", Args: args(cobra.ExactArgs(1)),
		RunE: func(_ *cobra.Command, argv []string) error {
			cfg, err := a.config()
			if err != nil {
				return err
			}
			if !cfg.RemoveStation(argv[0]) {
				return unknownStation(cfg, argv[0])
			}
			if err := a.saveConfig(); err != nil {
				return err
			}
			return a.printOK()
		},
	}

	return group("stream", "Play stream URLs and saved stations through the UPnP renderer",
		`Play, stop and inspect internet radio URLs through the receiver's UPnP
AVTransport renderer, and keep named stations (stream URLs) in the config
file to play by name. "stream relay" serves https streams, which the
receiver cannot fetch, and YouTube videos' audio as plain http from this
machine.`,
		"  yamaha-np stream play 'http://host/stream.mp3' --title 'My Station'\n"+
			"  yamaha-np stream add Zeppelin 'http://radiostreaming.ert.gr/ert-zeppelin'\n"+
			"  yamaha-np stream play zeppelin\n  yamaha-np stream list\n  yamaha-np stream state\n  yamaha-np stream stop\n"+
			"  yamaha-np stream relay 'https://example.com/live.mp3' --play",
		play, stop, state, a.relayCmd(), list, add, remove)
}

func unknownStation(cfg *config.Config, name string) error {
	msg := "no saved station " + strconv.Quote(name)
	if names := cfg.Names(); len(names) > 0 {
		msg += "; saved: " + strings.Join(names, ", ")
	} else {
		msg += `; add one with "stream add <name> <URL>"`
	}
	return &rn301.Error{Kind: rn301.KindUsage, Msg: msg}
}
