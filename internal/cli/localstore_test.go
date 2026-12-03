package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalStoreCRUD(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	out, errs, code := runCfg(t, nil, p, "tuner", "localstore", "list")
	if code != 0 || out != `{"localstore":[]}`+"\n" {
		t.Fatalf("empty list: %d %q %q", code, out, errs)
	}
	for _, bad := range [][]string{{"Sport", "abc"}, {"Sport", "120"}, {" ", "101.8"}} {
		if _, errs, code := runCfg(t, nil, p, append([]string{"tuner", "localstore", "add"}, bad...)...); code != 2 || errJSON(t, errs)["code"] != "usage" {
			t.Errorf("add %q: %d %q", bad, code, errs)
		}
	}
	if out, _, code := runCfg(t, nil, p, "tuner", "localstore", "add", "ERA Sport", "101.82"); code != 0 || out != `{"freq":101.8,"name":"ERA Sport","ok":true,"replaced":false}`+"\n" {
		t.Errorf("add: %d %q", code, out)
	}
	if out, _, code := runCfg(t, nil, p, "tuner", "localstore", "add", "Melodia", "99.2"); code != 0 || !strings.Contains(out, `"replaced":false`) {
		t.Errorf("add 2: %d %q", code, out)
	}
	if out, _, code := runCfg(t, nil, p, "tuner", "localstore", "add", "era sport", "103.3"); code != 0 || !strings.Contains(out, `"replaced":true`) {
		t.Errorf("replace: %d %q", code, out)
	}
	out, _, _ = runCfg(t, nil, p, "tuner", "localstore", "list")
	if out != `{"localstore":[{"name":"era sport","freq":103.3},{"name":"Melodia","freq":99.2}]}`+"\n" {
		t.Errorf("list: %q", out)
	}
	if _, _, code := runCfg(t, nil, p, "tuner", "localstore", "rm", "ERA SPORT"); code != 0 {
		t.Errorf("remove: %d", code)
	}
	_, errs, code = runCfg(t, nil, p, "tuner", "localstore", "remove", "era sport")
	if code != 2 || !strings.Contains(errs, "stored: Melodia") {
		t.Errorf("remove missing: %d %q", code, errs)
	}
	out, _, _ = runCfg(t, nil, p, "config", "show")
	if !strings.Contains(out, `"localstore":[{"name":"Melodia","freq":99.2}]`) {
		t.Errorf("config show: %q", out)
	}
}

func TestLocalStoreAddCurrent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte(`{"host":"192.0.2.1"}`), 0o644)
	f := newRecv(t)
	f.on("<Tuner><Play_Info>GetParam", 200, fixture(t, "tuner_play_info_seeking.xml"))
	if _, errs, code := runCfg(t, f, p, "tuner", "localstore", "add", "Here"); code != 2 || !strings.Contains(errs, "not on an FM frequency") {
		t.Errorf("while seeking: %d %q", code, errs)
	}
	f.on("<Tuner><Play_Info>GetParam", 200, fixture(t, "tuner_play_info.xml"))
	out, errs, code := runCfg(t, f, p, "tuner", "localstore", "add", "Here")
	if code != 0 || !strings.Contains(out, `"freq":102.8`) {
		t.Fatalf("add current: %d %q %q", code, out, errs)
	}
	ls, _ := readCfg(t, p)["localstore"].([]any)
	if len(ls) != 1 || ls[0].(map[string]any)["name"] != "Here" || ls[0].(map[string]any)["freq"] != 102.8 {
		t.Errorf("saved %v", ls)
	}
}

func TestLocalStoreTune(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte(`{"host":"192.0.2.1","localstore":[{"name":"ERA Sport","freq":101.8}]}`), 0o644)
	f := newRecv(t)
	if _, errs, code := runCfg(t, f, p, "tuner", "localstore", "tune", "nope"); code != 2 || !strings.Contains(errs, "stored: ERA Sport") {
		t.Errorf("unknown: %d %q", code, errs)
	}
	f.on(`cmd="PUT"`, 200, putOK)
	f.on("<Input_Sel>GetParam", 200, inputReply("NET RADIO"))
	if _, errs, code := runCfg(t, f, p, "tuner", "localstore", "tune", "era sport"); code != 0 || len(f.sent("<Input_Sel>TUNER</Input_Sel>")) != 1 {
		t.Errorf("wrong input not switched: %d %q", code, errs)
	}
	f.on("<Input_Sel>GetParam", 200, inputReply("TUNER"))
	out, errs, code := runCfg(t, f, p, "tuner", "localstore", "tune", "era sport")
	if code != 0 || out != `{"freq":101.8,"name":"ERA Sport","ok":true}`+"\n" {
		t.Fatalf("tune: %d %q %q", code, out, errs)
	}
	if len(f.sent("<FM><Val>10180</Val>")) != 2 { // switched run + already-TUNER run
		t.Errorf("tune PUT not sent")
	}
}
