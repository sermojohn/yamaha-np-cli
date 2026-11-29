package cli

import (
	"context"

	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
	"github.com/spf13/cobra"
)

func (a *app) systemCmd() *cobra.Command {
	info := a.leaf("info", "Show model, serial and firmware",
		"Show the model name, System_ID (serial), firmware version and which sources exist. [HA]",
		"  yamaha-np system info", cobra.NoArgs,
		func(ctx context.Context, c *rn301.Client, _ []string) (any, error) { return c.SystemInfo(ctx) })
	ns := a.leaf("network-standby", "Show whether Network Standby is on",
		`Show whether Network Standby is on ({"network_standby":true}). It must be on
for "power on" to work over the network.`,
		"  yamaha-np system network-standby", cobra.NoArgs,
		func(ctx context.Context, c *rn301.Client, _ []string) (any, error) {
			on, err := c.NetworkStandby(ctx)
			if err != nil {
				return nil, err
			}
			return map[string]bool{"network_standby": on}, nil
		})
	return group("system", "Receiver information", "Read receiver information and settings.",
		"  yamaha-np system info\n  yamaha-np system network-standby", info, ns)
}

func (a *app) rawCmd() *cobra.Command {
	mk := func(cmd string) *cobra.Command {
		return a.leaf(cmd+" <xml-fragment>", "Send a raw YNC "+cmdUpper(cmd),
			`Send the XML fragment inside <YAMAHA_AV cmd="`+cmdUpper(cmd)+`"> unchanged and print the
receiver's reply as {"rc":<n>,"body":"<xml>"}. A non-zero RC is not an
error here. See docs/yamaha-rn301-api.md for fragments.`,
			"  yamaha-np raw "+cmd+" '<Main_Zone><Volume><Lvl>GetParam</Lvl></Volume></Main_Zone>'", cobra.ExactArgs(1),
			func(ctx context.Context, c *rn301.Client, argv []string) (any, error) {
				return c.Raw(ctx, cmd, argv[0])
			})
	}
	return group("raw", "Send raw YNC XML (escape hatch)",
		"Send any YNC XML fragment for commands this CLI does not cover.",
		"  yamaha-np raw get '<System><Config>GetParam</Config></System>'", mk("get"), mk("put"))
}

func cmdUpper(s string) string {
	if s == "get" {
		return "GET"
	}
	return "PUT"
}
