package rn301

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func soapResp(action, inner string) string {
	return `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:` + action + `Response xmlns:u="urn:schemas-upnp-org:service:AVTransport:1">` + inner + `</u:` + action + `Response></s:Body></s:Envelope>`
}

func transportState(state string) string {
	return soapResp("GetTransportInfo", "<CurrentTransportState>"+state+"</CurrentTransportState><CurrentTransportStatus>OK</CurrentTransportStatus><CurrentSpeed>1</CurrentSpeed>")
}

func TestStreamState(t *testing.T) {
	f := newFake(t)
	f.on("u:GetTransportInfo", 200, fixture(t, "avt_transport_info.xml"))
	f.on("u:GetMediaInfo", 200, fixture(t, "avt_media_info.xml"))
	st, err := f.client().StreamState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := StreamState{State: "PLAYING", Status: "OK", URI: "http://radiostreaming.ert.gr/ert-zeppelin", Title: "Zeppelin"}
	if *st != want {
		t.Errorf("got %+v", *st)
	}
	r := f.requests()[0]
	if r.Path != "/AVTransport/ctrl" || r.Header.Get("SOAPACTION") != `"urn:schemas-upnp-org:service:AVTransport:1#GetTransportInfo"` {
		t.Errorf("path %q soapaction %q", r.Path, r.Header.Get("SOAPACTION"))
	}
	wantBody := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:GetTransportInfo xmlns:u="urn:schemas-upnp-org:service:AVTransport:1"><InstanceID>0</InstanceID></u:GetTransportInfo></s:Body></s:Envelope>`
	if r.Body != wantBody {
		t.Errorf("body %q", r.Body)
	}
}

func TestAVTFault(t *testing.T) {
	f := newFake(t)
	f.on("u:GetTransportInfo", 500, fixture(t, "avt_fault.xml"))
	_, err := f.client().StreamState(context.Background())
	e := mustKind(t, err, KindUPnP)
	if e.UPnPCode != 718 || !strings.Contains(e.Msg, "Invalid InstanceID") {
		t.Errorf("got %+v", e)
	}
}

func TestPlayStreamHTTPS(t *testing.T) {
	f := newFake(t)
	_, err := f.client().PlayStream(context.Background(), "https://example.com/s", "")
	mustKind(t, err, KindUsage)
	if len(f.requests()) != 0 {
		t.Error("requests sent")
	}
}

func setupPlayable(t *testing.T, f *fake) {
	f.on("Basic_Status", 200, fixture(t, "basic_status.xml"))
	f.on("<Input_Sel>GetParam", 200, inputReply("SERVER"))
	f.on("u:SetAVTransportURI", 200, soapResp("SetAVTransportURI", ""))
	f.on("u:Play ", 200, soapResp("Play", ""))
	f.on("u:GetTransportInfo", 200, transportState("PLAYING"))
	f.on("u:GetMediaInfo", 200, fixture(t, "avt_media_info.xml"))
}

func TestPlayStreamEscaping(t *testing.T) {
	f := newFake(t)
	setupPlayable(t, f)
	if _, err := f.client().PlayStream(context.Background(), "http://x/s?a=1&b=2", `Tom & "Jerry"`); err != nil {
		t.Fatal(err)
	}
	b := f.bodies("u:SetAVTransportURI")
	if len(b) != 1 {
		t.Fatalf("SetAVTransportURI sent %d times", len(b))
	}
	for _, want := range []string{
		"<CurrentURI>http://x/s?a=1&amp;b=2</CurrentURI>",
		"&lt;dc:title&gt;Tom &amp;amp; &amp;quot;Jerry&amp;quot;&lt;/dc:title&gt;",
		"protocolInfo=&quot;http-get:*:audio/mpeg:DLNA.ORG_PN=MP3&quot;",
		"&lt;upnp:class&gt;object.item.audioItem.musicTrack&lt;/upnp:class&gt;",
		"http://x/s?a=1&amp;amp;b=2&lt;/res&gt;",
	} {
		if !strings.Contains(b[0], want) {
			t.Errorf("body lacks %q\n%s", want, b[0])
		}
	}
	if f.requests()[2].Header.Get("SOAPACTION") != `"urn:schemas-upnp-org:service:AVTransport:1#SetAVTransportURI"` {
		t.Errorf("soapaction %q", f.requests()[2].Header.Get("SOAPACTION"))
	}
}

func TestPlayStreamDefaultTitle(t *testing.T) {
	f := newFake(t)
	setupPlayable(t, f)
	if _, err := f.client().PlayStream(context.Background(), "http://x/s", ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.bodies("u:SetAVTransportURI")[0], "&lt;dc:title&gt;Stream&lt;/dc:title&gt;") {
		t.Error("default title not Stream")
	}
}

func TestPlayStreamFlow(t *testing.T) {
	f := newFake(t)
	f.on("Basic_Status", 200, standbyStatus(t))
	f.on("<Power>On</Power>", 200, putOK)
	f.on("<Input_Sel>GetParam", 200, inputReply("TUNER"))
	f.on("<Input_Sel>SERVER</Input_Sel>", 200, putOK)
	f.on("u:SetAVTransportURI", 200, soapResp("SetAVTransportURI", ""))
	f.on("u:Play ", 200, soapResp("Play", ""))
	f.seq("u:GetTransportInfo", ok(transportState("TRANSITIONING")), ok(transportState("PLAYING")))
	f.on("u:GetMediaInfo", 200, fixture(t, "avt_media_info.xml"))

	st, err := f.client().PlayStream(context.Background(), "http://x/s", "X")
	if err != nil {
		t.Fatal(err)
	}
	if st.State != "PLAYING" {
		t.Errorf("state %+v", st)
	}
	var order []string
	for _, r := range f.requests() {
		for _, k := range []string{"Basic_Status", "<Power>On", "<Input_Sel>GetParam", "<Input_Sel>SERVER", "u:SetAVTransportURI", "u:Play ", "u:GetTransportInfo", "u:GetMediaInfo"} {
			if strings.Contains(r.Body, k) {
				order = append(order, k)
			}
		}
	}
	want := []string{"Basic_Status", "<Power>On", "<Input_Sel>GetParam", "<Input_Sel>SERVER", "u:SetAVTransportURI", "u:Play ", "u:GetTransportInfo", "u:GetTransportInfo", "u:GetMediaInfo"}
	if !reflect.DeepEqual(order, want) {
		t.Errorf("order %v\nwant  %v", order, want)
	}
	if !strings.Contains(f.bodies("u:Play ")[0], "<InstanceID>0</InstanceID><Speed>1</Speed>") {
		t.Error("Play lacks Speed 1")
	}
	if got := f.sleeps(); !reflect.DeepEqual(got, []time.Duration{6 * time.Second, 3 * time.Second, time.Second, time.Second}) {
		t.Errorf("sleeps %v", got)
	}
}

func TestPlayStreamTimeout(t *testing.T) {
	f := newFake(t)
	setupPlayable(t, f)
	f.on("u:GetTransportInfo", 200, transportState("TRANSITIONING"))
	_, err := f.client().PlayStream(context.Background(), "http://x/s", "")
	e := mustKind(t, err, KindTimeout)
	if !strings.Contains(e.Msg, "TRANSITIONING") {
		t.Errorf("msg %q", e.Msg)
	}
}

func TestStopStream(t *testing.T) {
	f := newFake(t)
	f.on("u:Stop ", 200, soapResp("Stop", ""))
	if err := f.client().StopStream(context.Background()); err != nil {
		t.Fatal(err)
	}
}
