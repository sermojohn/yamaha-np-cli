package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
)

// runCfg runs the CLI against f with the given config file and no
// YAMAHA_HOST, so the host can only come from --host or the config.
func runCfg(t *testing.T, f *fakeRecv, cfgPath string, args ...string) (string, string, int) {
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
	return runEnv(t, map[string]string{"YAMAHA_NP_CONFIG": cfgPath}, args...)
}

func readCfg(t *testing.T, p string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestHostIsRemembered(t *testing.T) {
	p := filepath.Join(t.TempDir(), "yamaha-np", "config.json")
	f := newRecv(t)
	f.on("Basic_Status", 200, fixture(t, "basic_status.xml"))
	if _, errs, code := runCfg(t, f, p, "status"); code != 2 || !strings.Contains(errs, "pass --host") {
		t.Fatalf("no host: %d %q", code, errs)
	}
	if _, errs, code := runCfg(t, f, p, "--host", "192.168.1.15", "status"); code != 0 {
		t.Fatalf("with host: %d %q", code, errs)
	}
	if h := readCfg(t, p)["host"]; h != "192.168.1.15" {
		t.Fatalf("saved host %v", h)
	}
	if _, errs, code := runCfg(t, f, p, "status"); code != 0 {
		t.Errorf("saved host not used: %d %q", code, errs)
	}
	// A receiver error still proves the address; it is saved.
	f.on("<Lvl><Val>", 200, ync("4", ""))
	if _, _, code := runCfg(t, f, p, "--host", "192.168.1.16", "volume", "set", "20"); code != 1 {
		t.Fatalf("standby: %d", code)
	}
	if h := readCfg(t, p)["host"]; h != "192.168.1.16" {
		t.Errorf("host after receiver error %v", h)
	}
}

func TestUnreachableHostNotRemembered(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if _, _, code := runCfg(t, nil, p, "--host", "127.0.0.1:1", "--timeout", "200ms", "status"); code != 3 {
		t.Fatalf("code %d", code)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("config written for an unreachable host: %v", err)
	}
}

func TestEnvHostNotRemembered(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	f := newRecv(t)
	f.on("Basic_Status", 200, fixture(t, "basic_status.xml"))
	old := testClientOptions
	t.Cleanup(func() { testClientOptions = old })
	testClientOptions = []rn301.Option{rn301.WithEndpoints(f.srv.URL+"/YamahaRemoteControl/ctrl", f.srv.URL+"/AVTransport/ctrl")}
	if _, errs, code := runEnv(t, map[string]string{"YAMAHA_NP_CONFIG": p, "YAMAHA_HOST": "10.0.0.2"}, "status"); code != 0 {
		t.Fatalf("%d %q", code, errs)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("YAMAHA_HOST was saved: %v", err)
	}
}

func TestStreamStations(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	out, errs, code := runCfg(t, nil, p, "stream", "list")
	if code != 0 || out != `{"stations":[]}`+"\n" {
		t.Fatalf("empty list: %d %q %q", code, out, errs)
	}
	if _, errs, code := runCfg(t, nil, p, "stream", "add", "Zep", "https://x/s"); code != 2 || errJSON(t, errs)["code"] != "usage" {
		t.Errorf("https accepted: %d %q", code, errs)
	}
	if out, _, code := runCfg(t, nil, p, "stream", "add", "Zep", "http://x/old"); code != 0 || out != `{"ok":true,"replaced":false}`+"\n" {
		t.Errorf("add: %d %q", code, out)
	}
	if out, _, code := runCfg(t, nil, p, "stream", "add", "Zeppelin", "http://radiostreaming.ert.gr/ert-zeppelin"); code != 0 || !strings.Contains(out, `"replaced":false`) {
		t.Errorf("add 2: %d %q", code, out)
	}
	if out, _, code := runCfg(t, nil, p, "stream", "add", "zep", "http://x/new"); code != 0 || !strings.Contains(out, `"replaced":true`) {
		t.Errorf("replace: %d %q", code, out)
	}
	out, _, _ = runCfg(t, nil, p, "stream", "list")
	if out != `{"stations":[{"name":"zep","url":"http://x/new"},{"name":"Zeppelin","url":"http://radiostreaming.ert.gr/ert-zeppelin"}]}`+"\n" {
		t.Errorf("list: %q", out)
	}
	if _, _, code := runCfg(t, nil, p, "stream", "rm", "ZEP"); code != 0 {
		t.Errorf("remove: %d", code)
	}
	_, errs, code = runCfg(t, nil, p, "stream", "remove", "zep")
	if code != 2 || !strings.Contains(errs, "saved: Zeppelin") {
		t.Errorf("remove missing: %d %q", code, errs)
	}
	out, _, _ = runCfg(t, nil, p, "config", "show")
	if !strings.Contains(out, `"path":"`+p+`"`) || !strings.Contains(out, `"name":"Zeppelin"`) {
		t.Errorf("config show: %q", out)
	}
}

func TestStreamPlayStation(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte(`{"host":"192.0.2.1","stations":[{"name":"Zeppelin","url":"http://radiostreaming.ert.gr/ert-zeppelin"}]}`), 0o644)
	f := newRecv(t)
	if _, errs, code := runCfg(t, f, p, "stream", "play", "nope"); code != 2 || !strings.Contains(errs, "saved: Zeppelin") {
		t.Errorf("unknown: %d %q", code, errs)
	}
	f.on("Basic_Status", 200, fixture(t, "basic_status.xml"))
	f.on("<Input_Sel>GetParam", 200, inputReply("SERVER"))
	f.on("u:SetAVTransportURI", 200, "<ok/>")
	f.on("u:Play ", 200, "<ok/>")
	f.on("u:GetTransportInfo", 200, fixture(t, "avt_transport_info.xml"))
	f.on("u:GetMediaInfo", 200, fixture(t, "avt_media_info.xml"))
	out, errs, code := runCfg(t, f, p, "stream", "play", "zeppelin")
	if code != 0 || !strings.Contains(out, `"state":"PLAYING"`) {
		t.Fatalf("play: %d %q %q", code, out, errs)
	}
	sent := f.sent("u:SetAVTransportURI")
	if len(sent) != 1 || !strings.Contains(sent[0], "http://radiostreaming.ert.gr/ert-zeppelin") || !strings.Contains(sent[0], "Zeppelin") {
		t.Errorf("SetAVTransportURI: %q", sent)
	}
	if _, errs, code := runCfg(t, f, p, "stream", "play", "zeppelin", "--title", "Zep FM"); code != 0 {
		t.Fatalf("play --title: %d %q", code, errs)
	}
	if sent := f.sent("u:SetAVTransportURI"); len(sent) != 2 || !strings.Contains(sent[1], "Zep FM") {
		t.Errorf("--title not used: %q", sent)
	}
	if _, errs, code := runCfg(t, f, p, "stream", "play", "http://x/s"); code != 0 {
		t.Fatalf("play URL: %d %q", code, errs)
	}
	if sent := f.sent("u:SetAVTransportURI"); len(sent) != 3 || !strings.Contains(sent[2], "http://x/s") || !strings.Contains(sent[2], "Stream") {
		t.Errorf("URL play: %q", sent)
	}
}

func TestStreamAddRejectsURLName(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if _, errs, code := runCfg(t, nil, p, "stream", "add", "http://a", "http://x/s"); code != 2 || !strings.Contains(errs, "://") {
		t.Errorf("%d %q", code, errs)
	}
	if _, _, code := runCfg(t, nil, p, "station", "list"); code != 2 {
		t.Errorf("station command still exists: %d", code)
	}
}

func TestInvalidConfigFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte("{"), 0o644)
	_, errs, code := runCfg(t, nil, p, "stream", "list")
	if code != 2 || !strings.Contains(errJSON(t, errs)["error"].(string), "not valid JSON") {
		t.Errorf("%d %q", code, errs)
	}
}
