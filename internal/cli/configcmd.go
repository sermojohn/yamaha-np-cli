package cli

import (
	"github.com/sermojohn/yamaha-np-cli/internal/config"
	"github.com/spf13/cobra"
)

func (a *app) configCmd() *cobra.Command {
	show := &cobra.Command{
		Use: "show", Short: "Show the config file",
		Long: `Print the config file's path and content:
{"path","host","youtube_cookies_browser","stations":[{"name","url"}],"localstore":[{"name","freq"}]}.
"host" is the last --host that reached the receiver; "youtube_cookies_browser"
is the last "stream relay --cookies-from-browser".`,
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
		"The config file holds the last receiver address, the saved stations and the\ntuner local store.",
		"  yamaha-np config show", show)
}
