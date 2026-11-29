package cli

import (
	"context"

	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
	"github.com/spf13/cobra"
)

const menuPageHelp = `

Prints the resulting menu page: {"source","status","layer","name",
"current_line","max_line","lines":[{"index","line","text","attribute"}]}.
"index" is the absolute position in the list (what "menu select" takes),
"line" is 1-8 on the page (what "menu open" takes). Attribute is Container
(folder), Item (station / track) or Unselectable.`

func (a *app) menuCmd() *cobra.Command {
	var src string
	mk := func(use, short, long, example string, v cobra.PositionalArgs, fn func(ctx context.Context, c *rn301.Client, argv []string) (*rn301.MenuPage, error)) *cobra.Command {
		c := a.leaf(use, short, long+menuPageHelp, example, v, func(ctx context.Context, c *rn301.Client, argv []string) (any, error) {
			return fn(ctx, c, argv)
		})
		c.Flags().StringVar(&src, "source", "", "menu source: netradio or server (default: the current input)")
		return c
	}

	list := mk("list", "Show the menu page", "Show the menu page currently displayed (8 lines).",
		"  yamaha-np menu list\n  yamaha-np menu list --source server", cobra.NoArgs,
		func(ctx context.Context, c *rn301.Client, _ []string) (*rn301.MenuPage, error) {
			return c.MenuList(ctx, src)
		})

	jump := mk("jump <N>", "Jump to item N of the list",
		`Move to the page holding absolute item N (1..max_line), waiting until the
menu is ready. A jump the receiver ignores is resent once after 2 s.`,
		"  yamaha-np menu jump 9", cobra.ExactArgs(1),
		func(ctx context.Context, c *rn301.Client, argv []string) (*rn301.MenuPage, error) {
			n, err := parseInt(argv[0], "item")
			if err != nil {
				return nil, err
			}
			return c.MenuJump(ctx, src, n)
		})

	sel := mk("select <N>", "Open or play item N of the list",
		`Open (folder) or play (station / track) absolute item N of the list:
jump to its page, then select its line. [HA]`,
		"  yamaha-np menu select 11 --source netradio", cobra.ExactArgs(1),
		func(ctx context.Context, c *rn301.Client, argv []string) (*rn301.MenuPage, error) {
			n, err := parseInt(argv[0], "item")
			if err != nil {
				return nil, err
			}
			return c.MenuSelect(ctx, src, n)
		})

	open := mk("open <1-8>", "Open or play a line of the page shown",
		"Open or play line 1-8 of the page currently shown. [HA]",
		"  yamaha-np menu open 1", cobra.ExactArgs(1),
		func(ctx context.Context, c *rn301.Client, argv []string) (*rn301.MenuPage, error) {
			n, err := parseInt(argv[0], "line")
			if err != nil {
				return nil, err
			}
			return c.MenuOpen(ctx, src, n)
		})

	back := mk("back", "Go up one menu level", "Go back up one menu level. [HA]",
		"  yamaha-np menu back", cobra.NoArgs,
		func(ctx context.Context, c *rn301.Client, _ []string) (*rn301.MenuPage, error) {
			return c.MenuBack(ctx, src)
		})

	return group("menu", "Browse NET RADIO and SERVER menus",
		`Browse the internet radio (NET RADIO) and media server (SERVER) menus. The
source is the current input unless --source is given; the input must be
selected for the receiver to update the menu. Every command waits until the
menu is ready (Menu_Status Ready).`,
		"  yamaha-np menu list\n  yamaha-np menu select 3\n  yamaha-np menu back",
		list, jump, sel, open, back)
}
