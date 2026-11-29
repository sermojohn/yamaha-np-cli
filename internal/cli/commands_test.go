package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTunerPresetNeedsTuner(t *testing.T) {
	f := newRecv(t)
	f.on("<Input_Sel>GetParam", 200, inputReply("SERVER"))
	f.on(`cmd="PUT"`, 200, putOK)
	_, errs, code := runCLI(t, f, "tuner", "preset", "5")
	if code != 1 || errJSON(t, errs)["code"] != "unsupported_on_input" || len(f.sent("<Preset_Sel>")) != 0 {
		t.Errorf("code %d err %q", code, errs)
	}
	out, errs, code := runCLI(t, f, "tuner", "preset", "5", "--switch")
	if code != 0 || out != `{"ok":true,"preset":5}`+"\n" {
		t.Errorf("code %d out %q err %q", code, out, errs)
	}
	if len(f.sent("<Input_Sel>TUNER</Input_Sel>")) != 1 || len(f.sent("<Preset_Sel>5</Preset_Sel>")) != 1 {
		t.Error("did not switch then select")
	}
}

func TestTunerPresetNext(t *testing.T) {
	f := newRecv(t)
	f.on("<Input_Sel>GetParam", 200, inputReply("TUNER"))
	f.on("<Tuner><Play_Info>GetParam", 200, fixture(t, "tuner_play_info.xml"))
	f.on("Preset_Sel_Item", 200, fixture(t, "tuner_presets.xml"))
	f.on(`cmd="PUT"`, 200, putOK)
	out, errs, code := runCLI(t, f, "tuner", "preset", "next")
	if code != 0 || out != `{"ok":true,"preset":23}`+"\n" {
		t.Errorf("code %d out %q err %q", code, out, errs)
	}
}

func TestTunerPresetsJSON(t *testing.T) {
	f := newRecv(t)
	f.on("Preset_Sel_Item", 200, fixture(t, "tuner_presets.xml"))
	out, errs, code := runCLI(t, f, "tuner", "presets")
	var ps []map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &ps) != nil || len(ps) != 39 {
		t.Fatalf("code %d out %q err %q", code, out, errs)
	}
	if !strings.HasPrefix(out, `[{"preset":1,"band":"FM","freq":87.9,"unit":"MHz"},`) {
		t.Errorf("out %q", out[:60])
	}
}

func TestTunerFreqAndSeek(t *testing.T) {
	f := newRecv(t)
	f.on("<Input_Sel>GetParam", 200, inputReply("TUNER"))
	f.on(`cmd="PUT"`, 200, putOK)
	f.seq("<Tuner><Play_Info>GetParam", fixture(t, "tuner_play_info_seeking.xml"), fixture(t, "tuner_play_info_tuning.xml"))
	if _, errs, code := runCLI(t, f, "tuner", "freq", "102.5"); code != 0 || len(f.sent("<Val>10250</Val>")) != 1 {
		t.Errorf("freq: code %d err %q", code, errs)
	}
	if _, errs, code := runCLI(t, f, "tuner", "freq", "abc"); code != 2 {
		t.Errorf("freq abc: code %d err %q", code, errs)
	}
	out, errs, code := runCLI(t, f, "tuner", "seek", "up")
	if code != 0 || !strings.Contains(out, `"ok":true`) || !strings.Contains(out, `"freq":102.85`) {
		t.Errorf("seek: code %d out %q err %q", code, out, errs)
	}
	if _, _, code := runCLI(t, f, "tuner", "seek", "sideways"); code != 2 {
		t.Errorf("seek sideways: code %d", code)
	}
}

func TestNextUsesCurrentInput(t *testing.T) {
	f := newRecv(t)
	f.on("<Input_Sel>GetParam", 200, inputReply("SERVER"))
	f.on(`cmd="PUT"`, 200, putOK)
	out, errs, code := runCLI(t, f, "next")
	if code != 0 || out != `{"ok":true}`+"\n" || len(f.sent("<SERVER><Play_Control><Playback>Skip Fwd</Playback></Play_Control></SERVER>")) != 1 {
		t.Errorf("code %d out %q err %q", code, out, errs)
	}
	f.on("<Input_Sel>GetParam", 200, inputReply("Spotify"))
	if _, errs, code := runCLI(t, f, "pause", "--source", "spotify"); code != 0 || len(f.sent("<Spotify><Play_Control><Playback>Pause</Playback>")) != 1 {
		t.Errorf("pause: code %d err %q", code, errs)
	}
}

func TestNowPlayingCLI(t *testing.T) {
	f := newRecv(t)
	f.on("<Input_Sel>GetParam", 200, inputReply("SERVER"))
	f.on("<SERVER><Play_Info>GetParam", 200, fixture(t, "server_play_info.xml"))
	out, errs, code := runCLI(t, f, "nowplaying")
	if code != 0 || !strings.Contains(out, `"song":"THE EAGLES - HOTEL CALIFORNIA (ADALT)"`) {
		t.Errorf("code %d out %q err %q", code, out, errs)
	}
}

func TestShuffleRepeatCLI(t *testing.T) {
	f := newRecv(t)
	f.on("<Input_Sel>GetParam", 200, inputReply("SERVER"))
	f.on(`cmd="PUT"`, 200, putOK)
	if _, errs, code := runCLI(t, f, "shuffle", "on"); code != 0 || len(f.sent("<Shuffle>On</Shuffle>")) != 1 {
		t.Errorf("shuffle: %d %q", code, errs)
	}
	if _, errs, code := runCLI(t, f, "repeat", "one"); code != 0 || len(f.sent("<Repeat>One</Repeat>")) != 1 {
		t.Errorf("repeat: %d %q", code, errs)
	}
	f.on("<Input_Sel>GetParam", 200, inputReply("TUNER"))
	if _, errs, code := runCLI(t, f, "shuffle", "off"); code != 1 || errJSON(t, errs)["code"] != "unsupported_on_input" {
		t.Errorf("shuffle on tuner: %d %q", code, errs)
	}
}

func TestMenuSelectCLI(t *testing.T) {
	f := newRecv(t)
	f.on("<NET_RADIO><List_Info>GetParam", 200, fixture(t, "netradio_list_page2.xml"))
	f.on(`cmd="PUT"`, 200, putOK)
	f.on("<Input_Sel>GetParam", 200, inputReply("NET RADIO"))
	out, errs, code := runCLI(t, f, "menu", "select", "11", "--source", "netradio")
	if code != 0 || !strings.HasPrefix(out, `{"source":"NET_RADIO","status":"Ready"`) {
		t.Errorf("code %d out %q err %q", code, out, errs)
	}
	if len(f.sent("<Jump_Line>11</Jump_Line>")) != 1 || len(f.sent("<Direct_Sel>Line_3</Direct_Sel>")) != 1 {
		t.Error("wrong PUTs")
	}
	if _, _, code := runCLI(t, f, "menu", "list", "--source", "netradio"); code != 0 {
		t.Errorf("list: %d", code)
	}
}

func TestStreamCLI(t *testing.T) {
	f := newRecv(t)
	if _, errs, code := runCLI(t, f, "stream", "play", "https://x/s"); code != 2 || errJSON(t, errs)["code"] != "usage" {
		t.Errorf("https: %d %q", code, errs)
	}
	f.on("u:GetTransportInfo", 200, fixture(t, "avt_transport_info.xml"))
	f.on("u:GetMediaInfo", 200, fixture(t, "avt_media_info.xml"))
	out, errs, code := runCLI(t, f, "stream", "state")
	if code != 0 || out != `{"state":"PLAYING","status":"OK","uri":"http://radiostreaming.ert.gr/ert-zeppelin","title":"Zeppelin"}`+"\n" {
		t.Errorf("state: %d %q %q", code, out, errs)
	}
	f.on("u:GetTransportInfo", 500, fixture(t, "avt_fault.xml"))
	_, errs, code = runCLI(t, f, "stream", "state")
	if m := errJSON(t, errs); code != 1 || m["code"] != "upnp" || m["upnp_code"] != float64(718) {
		t.Errorf("fault: %d %q", code, errs)
	}
}

func TestSystemCLI(t *testing.T) {
	f := newRecv(t)
	f.on("<System><Config>GetParam", 200, fixture(t, "system_config.xml"))
	f.on("Network_Standby", 200, fixture(t, "network_standby.xml"))
	if out, _, code := runCLI(t, f, "system", "info"); code != 0 || !strings.Contains(out, `"model":"R-N301"`) {
		t.Errorf("info: %d %q", code, out)
	}
	if out, _, code := runCLI(t, f, "system", "network-standby"); code != 0 || out != `{"network_standby":true}`+"\n" {
		t.Errorf("ns: %d %q", code, out)
	}
}

func TestRawCLI(t *testing.T) {
	f := newRecv(t)
	vol := fixture(t, "volume.xml")
	f.on("<Lvl>GetParam", 200, vol)
	out, errs, code := runCLI(t, f, "raw", "get", "<Main_Zone><Volume><Lvl>GetParam</Lvl></Volume></Main_Zone>")
	var r struct {
		RC   int    `json:"rc"`
		Body string `json:"body"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &r) != nil || r.RC != 0 || r.Body != vol {
		t.Errorf("code %d out %q err %q", code, out, errs)
	}
	if strings.Contains(out, `\u003c`) || !strings.Contains(out, `"body":"<YAMAHA_AV`) {
		t.Errorf("HTML-escaped body: %q", out)
	}
}

func TestHelpTuner(t *testing.T) {
	out, _, code := runEnv(t, nil, "tuner", "seek", "--help")
	if code != 0 || !strings.Contains(out, "Usage:") || !strings.Contains(out, "--switch") {
		t.Errorf("code %d out %q", code, out)
	}
}
