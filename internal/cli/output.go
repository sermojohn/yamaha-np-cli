package cli

import (
	"encoding/json"
	"errors"
	"io"

	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
)

// Exit codes.
const (
	exitOK       = 0
	exitReceiver = 1
	exitUsage    = 2
	exitNetwork  = 3
)

func encode(w io.Writer, v any, pretty bool) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if pretty {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(v)
}

// printJSON writes v to stdout as JSON.
func (a *app) printJSON(v any) error { return encode(a.stdout, v, a.pretty) }

// okJSON is the reply of a set command.
func (a *app) printOK() error { return a.printJSON(map[string]bool{"ok": true}) }

// asError returns err as an *rn301.Error. Errors that do not come from the
// client (cobra's argument and flag errors) are usage errors.
func asError(err error) *rn301.Error {
	var e *rn301.Error
	if errors.As(err, &e) {
		return e
	}
	return &rn301.Error{Kind: rn301.KindUsage, Msg: err.Error()}
}

func exitCode(err error) int {
	switch asError(err).Kind {
	case rn301.KindUsage:
		return exitUsage
	case rn301.KindNetwork:
		return exitNetwork
	default:
		return exitReceiver
	}
}

type errorJSON struct {
	Error    string `json:"error"`
	Code     string `json:"code"`
	RC       int    `json:"rc,omitempty"`
	UPnPCode int    `json:"upnp_code,omitempty"`
}

func writeError(w io.Writer, err error, pretty bool) {
	e := asError(err)
	_ = encode(w, errorJSON{Error: e.Msg, Code: string(e.Kind), RC: e.RC, UPnPCode: e.UPnPCode}, pretty)
}
