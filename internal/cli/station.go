package cli

import (
	"context"
	"strconv"
	"strings"

	"github.com/sermojohn/yamaha-np-cli/internal/config"
	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
	"github.com/spf13/cobra"
)

func (a *app) stationCmd() *cobra.Command {
	list := &cobra.Command{
		Use: "list", Short: "List the saved stations",
		Long:    `Print the saved stations as {"stations":[{"name","url"}]}. No receiver needed.`,
		Example: "  yamaha-np station list", Args: args(cobra.NoArgs),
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
"stream play". Prints {"ok":true,"replaced":<bool>}. No receiver needed.`,
		Example: "  yamaha-np station add 'KISS FM' 'http://antares.dribbcast.com/proxy/kiss961?mp=/stream'",
		Args:    args(cobra.ExactArgs(2)),
		RunE: func(_ *cobra.Command, argv []string) error {
			name, url := strings.TrimSpace(argv[0]), strings.TrimSpace(argv[1])
			if name == "" {
				return &rn301.Error{Kind: rn301.KindUsage, Msg: "station name must not be empty"}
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
		Example: "  yamaha-np station remove 'KISS FM'", Args: args(cobra.ExactArgs(1)),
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

	play := &cobra.Command{
		Use: "play <name>", Short: "Play a saved station",
		Long: `Play a saved station through the receiver's UPnP renderer, exactly like
"stream play <URL> --title <name>" (powers on, switches to SERVER, waits for
PLAYING). Prints the stream state.`,
		Example: "  yamaha-np station play 'KISS FM'", Args: args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, argv []string) error {
			// Look the station up before a receiver address is needed.
			cfg, err := a.config()
			if err != nil {
				return err
			}
			i := cfg.Find(argv[0])
			if i < 0 {
				return unknownStation(cfg, argv[0])
			}
			s := cfg.Stations[i]
			return a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
				st, err := c.PlayStream(ctx, s.URL, s.Name)
				if err != nil {
					return err
				}
				return a.printJSON(st)
			})(cmd, argv)
		},
	}

	return group("station", "Saved network stations (stream URLs)",
		`Keep a list of named internet radio stream URLs in the config file and
play them by name.`,
		"  yamaha-np station add Zeppelin 'http://radiostreaming.ert.gr/ert-zeppelin'\n  yamaha-np station play zeppelin\n  yamaha-np station list",
		list, add, remove, play)
}

func unknownStation(cfg *config.Config, name string) error {
	msg := "no saved station " + strconv.Quote(name)
	if names := cfg.Names(); len(names) > 0 {
		msg += "; saved: " + strings.Join(names, ", ")
	} else {
		msg += `; add one with "station add <name> <URL>"`
	}
	return &rn301.Error{Kind: rn301.KindUsage, Msg: msg}
}

func (a *app) configCmd() *cobra.Command {
	show := &cobra.Command{
		Use: "show", Short: "Show the config file",
		Long: `Print the config file's path and content:
{"path","host","stations":[{"name","url"}]}. "host" is the last --host that
reached the receiver.`,
		Example: "  yamaha-np config show", Args: args(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			cfg, err := a.config()
			if err != nil {
				return err
			}
			return a.printJSON(struct {
				Path string `json:"path"`
				*config.Config
			}{a.cfgPath, cfg})
		},
	}
	return group("config", "Inspect the config file",
		"The config file holds the last receiver address and the saved stations.",
		"  yamaha-np config show", show)
}
