package rn301

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const volumeFrag = "<Main_Zone><Volume><Lvl>GetParam</Lvl></Volume></Main_Zone>"

func TestGetSendsExactEnvelope(t *testing.T) {
	f := newFake(t)
	want := fixture(t, "volume.xml")
	f.on("<Lvl>GetParam", 200, want)

	got, err := f.client().Get(context.Background(), volumeFrag)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("body = %q, want %q", got, want)
	}
	reqs := f.requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %d", len(reqs))
	}
	r := reqs[0]
	wantBody := `<?xml version="1.0" encoding="utf-8"?><YAMAHA_AV cmd="GET">` + volumeFrag + `</YAMAHA_AV>`
	if r.Body != wantBody {
		t.Errorf("request body = %q, want %q", r.Body, wantBody)
	}
	if ct := r.Header.Get("Content-Type"); ct != `text/xml; charset="utf-8"` {
		t.Errorf("Content-Type = %q", ct)
	}
	if r.Path != "/YamahaRemoteControl/ctrl" {
		t.Errorf("path = %q", r.Path)
	}
}

func TestPutUsesPutCmd(t *testing.T) {
	f := newFake(t)
	f.on("Power", 200, `<YAMAHA_AV rsp="PUT" RC="0"></YAMAHA_AV>`)
	if _, err := f.client().Put(context.Background(), "<System><Power_Control><Power>On</Power></Power_Control></System>"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.requests()[0].Body, `<YAMAHA_AV cmd="PUT">`) {
		t.Errorf("body %q", f.requests()[0].Body)
	}
}

func TestRCErrors(t *testing.T) {
	ctx := context.Background()

	t.Run("rc3", func(t *testing.T) {
		f := newFake(t)
		f.on("Lvl", 200, ync("3", ""))
		_, err := f.client().Get(ctx, volumeFrag)
		if e := mustKind(t, err, KindInvalidValue); e.RC != 3 {
			t.Errorf("RC = %d", e.RC)
		}
	})

	t.Run("rc4 persistent", func(t *testing.T) {
		f := newFake(t)
		f.on("Lvl", 200, ync("4", ""))
		_, err := f.client().Get(ctx, volumeFrag)
		if e := mustKind(t, err, KindStandby); e.RC != 4 {
			t.Errorf("RC = %d", e.RC)
		}
		if got := f.totalSlept(); got != 2*time.Second {
			t.Errorf("slept %v, want 2s", got)
		}
		for _, s := range f.sleeps() {
			if s != 250*time.Millisecond {
				t.Errorf("sleep step %v, want 250ms", s)
			}
		}
	})

	t.Run("rc4 then ok", func(t *testing.T) {
		f := newFake(t)
		f.seq("Lvl", ok(ync("4", "")), ok(ync("0", "<x/>")))
		if _, err := f.client().Get(ctx, volumeFrag); err != nil {
			t.Fatal(err)
		}
		if n := len(f.sleeps()); n != 1 {
			t.Errorf("sleeps = %d, want 1", n)
		}
	})

	t.Run("unknown rc", func(t *testing.T) {
		f := newFake(t)
		f.on("Lvl", 200, ync("5", ""))
		_, err := f.client().Get(ctx, volumeFrag)
		if e := mustKind(t, err, KindProtocol); e.RC != 5 {
			t.Errorf("RC = %d", e.RC)
		}
	})
}

func TestRC4NoRetryWithNoWait(t *testing.T) {
	f := newFake(t)
	f.on("Lvl", 200, ync("4", ""))
	_, err := f.client(WithNoWait()).Get(context.Background(), volumeFrag)
	mustKind(t, err, KindStandby)
	if n := len(f.requests()); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
}

func TestHTTP400(t *testing.T) {
	f := newFake(t)
	f.on("Lvl", 400, "")
	_, err := f.client().Get(context.Background(), volumeFrag)
	mustKind(t, err, KindUnsupported)
}

func TestNetworkError(t *testing.T) {
	t.Run("closed port", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		l.Close()
		c := New(addr, WithTimeout(time.Second))
		_, err = c.Get(context.Background(), volumeFrag)
		mustKind(t, err, KindNetwork)
	})

	t.Run("timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(300 * time.Millisecond)
		}))
		defer srv.Close()
		c := New("x", WithTimeout(50*time.Millisecond), WithEndpoints(srv.URL+"/YamahaRemoteControl/ctrl", srv.URL+"/AVTransport/ctrl"))
		_, err := c.Get(context.Background(), volumeFrag)
		e := mustKind(t, err, KindNetwork)
		if !strings.Contains(e.Msg, "timeout") {
			t.Errorf("msg %q lacks timeout", e.Msg)
		}
	})
}
