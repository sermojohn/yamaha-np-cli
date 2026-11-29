package cli

import (
	"strings"
	"testing"
)

// Final review: Critical 1 — a mistyped subcommand is a usage error, not help + exit 0.
func TestSubcommandTypo(t *testing.T) {
	for _, args := range [][]string{{"volume", "sett", "25"}, {"power", "of"}, {"tuner", "prest", "1"}, {"mute", "onn"}} {
		out, errs, code := runCLI(t, nil, args...)
		if code != 2 || out != "" || errJSON(t, errs)["code"] != "usage" {
			t.Errorf("%v: code %d out %q err %q", args, code, out, errs)
		}
	}
	out, _, code := runCLI(t, nil, "volume")
	if code != 0 || !strings.Contains(out, "Usage:") {
		t.Errorf("bare group: code %d out %q", code, out)
	}
}
