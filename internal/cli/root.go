// Package cli implements the yamaha-np command line on top of pkg/rn301.
package cli

import (
	"context"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/sermojohn/yamaha-np-cli/internal/config"
	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
	"github.com/spf13/cobra"
)

// testClientOptions are appended to every client's options (tests point the
// client at a fake receiver and make waits instant).
var testClientOptions []rn301.Option

type app struct {
	stdout, stderr io.Writer
	getenv         func(string) string

	host    string
	timeout time.Duration
	noWait  bool
	pretty  bool

	cfg     *config.Config // loaded on first use
	cfgPath string
}

// Execute runs the CLI with os.Args and returns the process exit code.
func Execute() int {
	return run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv)
}

func run(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	a := &app{stdout: stdout, stderr: stderr, getenv: getenv}
	root := newRoot(a)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := root.ExecuteContext(ctx); err != nil {
		writeError(stderr, err, a.pretty)
		return exitCode(err)
	}
	return exitOK
}

const rootLong = `yamaha-np controls a Yamaha R-N301 network receiver over the LAN through
its HTTP control API (YNC XML) and its UPnP stream renderer.

The receiver's address comes from --host, the YAMAHA_HOST environment
variable, or the config file, in that order. A --host that reaches the
receiver is saved in the config file, so later commands need no address.
The config file also holds named stream stations (see "stream"); its path is
$YAMAHA_NP_CONFIG or the user config directory (see "config show").

Every command prints JSON on stdout; set commands print {"ok":true}.
Errors are printed as JSON on stderr:

  {"error":"<message>","code":"<kind>","rc":<receiver code>}

Exit codes:
  0  success
  1  receiver error (rejected value, standby, unsupported on input, timeout)
  2  usage error (bad arguments, missing --host, value out of range)
  3  network error (receiver unreachable)

Commands wait for the receiver where it needs time (after power on, after an
input switch, while menus load, while seeking); --no-wait turns that off.
Commands marked [HA] come from the Home Assistant R-N301 integration and have
not been verified on a real receiver by this project.`

func newRoot(a *app) *cobra.Command {
	root := &cobra.Command{
		Use:   "yamaha-np",
		Short: "Control a Yamaha R-N301 network receiver",
		Long:  rootLong,
		Example: `  yamaha-np --host 192.168.1.15 status
  yamaha-np status                # uses the saved host
  yamaha-np power on && yamaha-np volume set 25 && yamaha-np input set tuner && yamaha-np tuner preset 1`,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	pf := root.PersistentFlags()
	pf.StringVar(&a.host, "host", "", "receiver IP or hostname (default $YAMAHA_HOST, then the saved host)")
	pf.DurationVar(&a.timeout, "timeout", 5*time.Second, "per-request HTTP timeout")
	pf.BoolVar(&a.noWait, "no-wait", false, "skip built-in waits, polls and retries")
	pf.BoolVar(&a.pretty, "pretty", false, "indent JSON output")
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		return &rn301.Error{Kind: rn301.KindUsage, Msg: err.Error()}
	})

	root.AddCommand(
		a.statusCmd(), a.powerCmd(), a.volumeCmd(), a.muteCmd(), a.inputCmd(),
		a.tunerCmd(), a.menuCmd(), a.streamCmd(), a.systemCmd(), a.rawCmd(),
		a.configCmd(),
	)
	root.AddCommand(a.playbackCmds()...)
	return root
}

// config loads the config file once per run.
func (a *app) config() (*config.Config, error) {
	if a.cfg != nil {
		return a.cfg, nil
	}
	p, err := config.Path(a.getenv)
	if err != nil {
		return nil, &rn301.Error{Kind: rn301.KindUsage, Msg: err.Error()}
	}
	c, err := config.Load(p)
	if err != nil {
		return nil, &rn301.Error{Kind: rn301.KindUsage, Msg: err.Error()}
	}
	a.cfg, a.cfgPath = c, p
	return c, nil
}

// saveConfig writes the loaded config back to its file.
func (a *app) saveConfig() error {
	if err := a.cfg.Save(a.cfgPath); err != nil {
		return &rn301.Error{Kind: rn301.KindUsage, Msg: "cannot write config file: " + err.Error()}
	}
	return nil
}

// client builds the receiver client from the global flags.
func (a *app) client() (*rn301.Client, error) {
	host, err := a.receiverHost()
	if err != nil {
		return nil, err
	}
	opts := []rn301.Option{rn301.WithTimeout(a.timeout)}
	if a.noWait {
		opts = append(opts, rn301.WithNoWait())
	}
	return rn301.New(host, append(opts, testClientOptions...)...), nil
}

// receiverHost is the receiver's address: --host, else $YAMAHA_HOST, else
// the host saved in the config file.
func (a *app) receiverHost() (string, error) {
	host := a.host
	if host == "" {
		host = a.getenv("YAMAHA_HOST")
	}
	if host == "" {
		cfg, err := a.config()
		if err != nil {
			return "", err
		}
		host = cfg.Host
	}
	if host == "" {
		return "", &rn301.Error{Kind: rn301.KindUsage, Msg: "no receiver address: pass --host once (it is saved) or set YAMAHA_HOST"}
	}
	return host, nil
}

// rememberHost saves --host in the config file after a command that reached
// the receiver (any outcome but a network error). Saving is best effort: the
// command's own result is what the user asked for.
func (a *app) rememberHost(cmdErr error) {
	if a.host == "" || (cmdErr != nil && asError(cmdErr).Kind == rn301.KindNetwork) {
		return
	}
	cfg, err := a.config()
	if err != nil || cfg.Host == a.host {
		return
	}
	cfg.Host = a.host
	_ = a.saveConfig()
}

// with returns a RunE that builds the client and runs f.
func (a *app) with(f func(ctx context.Context, c *rn301.Client, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		c, err := a.client()
		if err != nil {
			return err
		}
		err = f(cmd.Context(), c, args)
		a.rememberHost(err)
		return err
	}
}

// args wraps a cobra positional-args validator so its error is a usage error.
func args(v cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, a []string) error {
		if err := v(cmd, a); err != nil {
			return &rn301.Error{Kind: rn301.KindUsage, Msg: err.Error() + " (see --help)"}
		}
		return nil
	}
}

func parseInt(s, what string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, &rn301.Error{Kind: rn301.KindUsage, Msg: what + " must be a number, got " + strconv.Quote(s)}
	}
	return n, nil
}

// group makes a parent command that only holds subcommands.
func group(use, short, long, example string, subs ...*cobra.Command) *cobra.Command {
	c := &cobra.Command{Use: use, Short: short, Long: long, Example: example}
	c.AddCommand(subs...)
	// Without RunE cobra prints help and exits 0 for a mistyped subcommand.
	c.RunE = func(cmd *cobra.Command, argv []string) error {
		if len(argv) == 0 {
			return cmd.Help()
		}
		var names []string
		for _, sc := range cmd.Commands() {
			names = append(names, sc.Name())
		}
		return &rn301.Error{Kind: rn301.KindUsage, Msg: "unknown command " + strconv.Quote(argv[0]) + " for " +
			strconv.Quote(cmd.CommandPath()) + "; valid: " + strings.Join(names, ", ")}
	}
	return c
}
