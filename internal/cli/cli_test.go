package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
	"github.com/spf13/cobra"
)

// fakeRecv is a minimal scripted receiver: the newest rule whose substring is
// in the request body wins; seq rules step through replies, the last repeats.
type fakeRecv struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	rules  []*fakeRule
	bodies []string
}

type fakeRule struct {
	match   string
	status  []int
	replies []string
	next    int
}

func newRecv(t *testing.T) *fakeRecv {
	f := &fakeRecv{t: t}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.bodies = append(f.bodies, string(b))
		var status int
		var body string
		found := false
		for i := len(f.rules) - 1; i >= 0 && !found; i-- {
			ru := f.rules[i]
			if strings.Contains(string(b), ru.match) {
				idx := min(ru.next, len(ru.replies)-1)
				ru.next++
				status, body, found = ru.status[idx], ru.replies[idx], true
			}
		}
		f.mu.Unlock()
		if !found {
			t.Errorf("fake: no rule for %q", b)
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRecv) on(match string, status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rules = append(f.rules, &fakeRule{match: match, status: []int{status}, replies: []string{body}})
}

func (f *fakeRecv) seq(match string, bodies ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := make([]int, len(bodies))
	for i := range st {
		st[i] = 200
	}
	f.rules = append(f.rules, &fakeRule{match: match, status: st, replies: bodies})
}

func (f *fakeRecv) sent(substr string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, b := range f.bodies {
		if strings.Contains(b, substr) {
			out = append(out, b)
		}
	}
	return out
}

const putOK = `<YAMAHA_AV rsp="PUT" RC="0"></YAMAHA_AV>`

func ync(rc, inner string) string {
	return `<YAMAHA_AV rsp="GET" RC="` + rc + `">` + inner + `</YAMAHA_AV>`
}

func inputReply(in string) string {
	return ync("0", "<Main_Zone><Input><Input_Sel>"+in+"</Input_Sel></Input></Main_Zone>")
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "pkg", "rn301", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// runCLI runs the CLI against f (nil = no test endpoints) with --host set.
func runCLI(t *testing.T, f *fakeRecv, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	old := testClientOptions
	t.Cleanup(func() { testClientOptions = old })
	testClientOptions = nil
	if f != nil {
		testClientOptions = []rn301.Option{
			rn301.WithEndpoints(f.srv.URL+"/YamahaRemoteControl/ctrl", f.srv.URL+"/AVTransport/ctrl"),
			rn301.WithSleep(func(context.Context, time.Duration) error { return nil }),
		}
	}
	env := map[string]string{"YAMAHA_HOST": "192.0.2.1"}
	return runEnv(t, env, args...)
}

func runEnv(t *testing.T, env map[string]string, args ...string) (string, string, int) {
	t.Helper()
	e := map[string]string{
		// Never touch the real config file.
		"YAMAHA_NP_CONFIG": filepath.Join(t.TempDir(), "config.json"),
	}
	for k, v := range env {
		e[k] = v
	}
	env = e
	var out, errb bytes.Buffer
	code := run(args, &out, &errb, func(k string) string { return env[k] })
	return out.String(), errb.String(), code
}

func errJSON(t *testing.T, stderr string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(stderr), &m); err != nil {
		t.Fatalf("stderr is not JSON: %q", stderr)
	}
	return m
}

func TestStatusJSON(t *testing.T) {
	f := newRecv(t)
	f.on("Basic_Status", 200, fixture(t, "basic_status.xml"))
	out, errs, code := runCLI(t, f, "status")
	if code != 0 || out != `{"power":"On","volume":25,"mute":false,"input":"SERVER"}`+"\n" {
		t.Errorf("code %d out %q err %q", code, out, errs)
	}
	out, _, _ = runCLI(t, f, "--pretty", "status")
	if !strings.Contains(out, "\n  \"power\": \"On\"") {
		t.Errorf("not pretty: %q", out)
	}
}

func TestHostRequired(t *testing.T) {
	_, errs, code := runEnv(t, map[string]string{}, "status")
	if code != 2 || errJSON(t, errs)["code"] != "usage" {
		t.Errorf("code %d stderr %q", code, errs)
	}
}

func TestHostFromEnv(t *testing.T) {
	f := newRecv(t)
	f.on("Basic_Status", 200, fixture(t, "basic_status.xml"))
	if _, errs, code := runCLI(t, f, "status"); code != 0 {
		t.Errorf("code %d %s", code, errs)
	}
	if _, errs, code := runCLI(t, f, "--host", "10.0.0.9", "status"); code != 0 {
		t.Errorf("flag host: code %d %s", code, errs)
	}
}

func TestUnreachable(t *testing.T) {
	start := time.Now()
	out, errs, code := runCLI(t, nil, "--host", "127.0.0.1:1", "--timeout", "200ms", "status")
	if code != 3 || out != "" || errJSON(t, errs)["code"] != "network" {
		t.Errorf("code %d out %q err %q", code, out, errs)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

func TestStandbyError(t *testing.T) {
	f := newRecv(t)
	f.on("<Lvl><Val>", 200, ync("4", ""))
	out, errs, code := runCLI(t, f, "volume", "set", "20")
	m := errJSON(t, errs)
	if code != 1 || out != "" || m["code"] != "standby" || m["rc"] != float64(4) {
		t.Errorf("code %d out %q err %q", code, out, errs)
	}
}

func TestVolumeSetValidation(t *testing.T) {
	f := newRecv(t)
	for _, v := range []string{"150", "abc"} {
		_, errs, code := runCLI(t, f, "volume", "set", v)
		if code != 2 || errJSON(t, errs)["code"] != "usage" {
			t.Errorf("%s: code %d err %q", v, code, errs)
		}
	}
	if _, errs, code := runCLI(t, f, "volume", "set"); code != 2 || errJSON(t, errs)["code"] != "usage" {
		t.Errorf("missing arg: code %d err %q", code, errs)
	}
}

func TestVolumeUp(t *testing.T) {
	f := newRecv(t)
	f.on("<Lvl>GetParam", 200, fixture(t, "volume.xml"))
	f.on("<Lvl><Val>", 200, putOK)
	out, errs, code := runCLI(t, f, "volume", "up", "--step", "3")
	if code != 0 || out != `{"ok":true,"volume":28}`+"\n" {
		t.Errorf("code %d out %q err %q", code, out, errs)
	}
}

func TestInputSet(t *testing.T) {
	f := newRecv(t)
	f.on("<Input_Sel>GetParam", 200, inputReply("TUNER"))
	f.on(`cmd="PUT"`, 200, putOK)
	out, errs, code := runCLI(t, f, "input", "set", "netradio")
	if code != 0 || out != `{"ok":true}`+"\n" || len(f.sent("<Input_Sel>NET RADIO</Input_Sel>")) != 1 {
		t.Errorf("code %d out %q err %q", code, out, errs)
	}
}

func TestPowerAndMute(t *testing.T) {
	f := newRecv(t)
	f.on("Basic_Status", 200, fixture(t, "basic_status.xml"))
	f.on(`cmd="PUT"`, 200, putOK)
	for args, want := range map[string]string{
		"power get": `{"power":"On"}`, "power standby": `{"ok":true}`, "power on": `{"ok":true}`,
		"mute get": `{"mute":false}`, "mute on": `{"ok":true}`, "input get": `{"input":"SERVER"}`,
	} {
		if args == "input get" {
			f.on("<Input_Sel>GetParam", 200, inputReply("SERVER"))
		}
		out, errs, code := runCLI(t, f, strings.Fields(args)...)
		if code != 0 || out != want+"\n" {
			t.Errorf("%s: code %d out %q err %q", args, code, out, errs)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	_, errs, code := runCLI(t, nil, "frobnicate")
	if code != 2 || errJSON(t, errs)["code"] != "usage" {
		t.Errorf("code %d err %q", code, errs)
	}
}

func TestHelpEverywhere(t *testing.T) {
	root := newRoot(&app{getenv: func(string) string { return "" }})
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Name() == "help" {
			return
		}
		if c.Short == "" || c.Long == "" || c.Example == "" {
			t.Errorf("%q lacks Short/Long/Example", c.CommandPath())
		}
		for _, sc := range c.Commands() {
			walk(sc)
		}
	}
	walk(root)
	for _, args := range [][]string{{"--help"}, {"volume", "set", "--help"}, {"help", "volume"}} {
		out, _, code := runEnv(t, nil, args...)
		if code != 0 || !strings.Contains(out, "Usage:") {
			t.Errorf("%v: code %d out %q", args, code, out)
		}
	}
}
