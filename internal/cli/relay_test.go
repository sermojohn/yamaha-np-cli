package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
)

// syncBuf is a bytes.Buffer safe to read while the command writes to it.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// startRelay runs "stream relay" until the test ends and returns its first
// output line, decoded.
func startRelay(t *testing.T, env map[string]string, args ...string) map[string]any {
	t.Helper()
	out, errb := &syncBuf{}, &syncBuf{}
	a := &app{stdout: out, stderr: errb, getenv: func(k string) string { return env[k] }}
	root := newRoot(a)
	root.SetArgs(append([]string{"stream", "relay", "--listen", "127.0.0.1:0"}, args...))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- root.ExecuteContext(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("relay returned %v", err)
		}
	})
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if line, _, ok := strings.Cut(out.String(), "\n"); ok {
			var m map[string]any
			if err := json.Unmarshal([]byte(line), &m); err != nil {
				t.Fatalf("output %q: %v", line, err)
			}
			return m
		}
		select {
		case err := <-done:
			t.Fatalf("relay ended early: %v, stderr %q", err, errb.String())
		default:
		}
	}
	t.Fatalf("no output; stderr %q", errb.String())
	return nil
}

func TestStreamRelayServes(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		io.WriteString(w, "mp3 bytes")
	}))
	defer up.Close()
	env := map[string]string{"YAMAHA_NP_CONFIG": filepath.Join(t.TempDir(), "config.json")}

	m := startRelay(t, env, up.URL+"/live")
	u, _ := m["url"].(string)
	if m["relaying"] != up.URL+"/live" || !strings.HasPrefix(u, "http://127.0.0.1:") || !strings.HasSuffix(u, "/stream") {
		t.Fatalf("output %v", m)
	}
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.Header.Get("Content-Type") != "audio/mpeg" || string(b) != "mp3 bytes" {
		t.Errorf("relayed %q %q", resp.Header.Get("Content-Type"), b)
	}
}

func TestStreamRelayPlay(t *testing.T) {
	f := newRecv(t)
	f.on("<Power>GetParam", 200, ync("0", "<Main_Zone><Basic_Status><Power_Control><Power>On</Power></Power_Control></Basic_Status></Main_Zone>"))
	f.on("Basic_Status", 200, fixture(t, "basic_status.xml"))
	f.on("<Input_Sel>GetParam", 200, inputReply("SERVER"))
	f.on("u:SetAVTransportURI", 200, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:SetAVTransportURIResponse xmlns:u="urn:schemas-upnp-org:service:AVTransport:1"/></s:Body></s:Envelope>`)
	f.on("u:Play", 200, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:PlayResponse xmlns:u="urn:schemas-upnp-org:service:AVTransport:1"/></s:Body></s:Envelope>`)
	f.on("u:GetTransportInfo", 200, fixture(t, "avt_transport_info.xml"))
	f.on("u:GetMediaInfo", 200, fixture(t, "avt_media_info.xml"))
	old := testClientOptions
	t.Cleanup(func() { testClientOptions = old })
	testClientOptions = []rn301.Option{
		rn301.WithEndpoints(f.srv.URL+"/YamahaRemoteControl/ctrl", f.srv.URL+"/AVTransport/ctrl"),
		rn301.WithSleep(func(context.Context, time.Duration) error { return nil }),
	}
	env := map[string]string{"YAMAHA_HOST": "127.0.0.1", "YAMAHA_NP_CONFIG": filepath.Join(t.TempDir(), "config.json")}

	m := startRelay(t, env, "https://example.com/live", "--play", "--title", "Live")
	st, _ := m["state"].(map[string]any)
	if st == nil || st["state"] != "PLAYING" {
		t.Errorf("output %v", m)
	}
	sent := f.sent("u:SetAVTransportURI")
	if len(sent) != 1 || !strings.Contains(sent[0], m["url"].(string)) || !strings.Contains(sent[0], "Live") {
		t.Errorf("SetAVTransportURI %q, relay url %v", sent, m["url"])
	}
}

func TestStreamRelayArgs(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	for _, tc := range []struct{ args []string }{
		{[]string{"stream", "relay", "ftp://x/s"}},
		{[]string{"stream", "relay", "nosuch"}},
		{[]string{"stream", "relay"}},
		{[]string{"stream", "relay", "https://x/s", "--listen", "bad:address:1"}},
	} {
		if _, errs, code := runEnv(t, map[string]string{"YAMAHA_NP_CONFIG": p}, tc.args...); code != 2 || errJSON(t, errs)["code"] != "usage" {
			t.Errorf("%v: %d %q", tc.args, code, errs)
		}
	}
	// --play needs a receiver address.
	if _, errs, code := runEnv(t, map[string]string{"YAMAHA_NP_CONFIG": p}, "stream", "relay", "https://x/s", "--play"); code != 2 || !strings.Contains(errs, "no receiver address") {
		t.Errorf("play without host: %d %q", code, errs)
	}
}
