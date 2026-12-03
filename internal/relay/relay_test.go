package relay

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// get sends a raw HTTP/1.1 request to srv and returns the raw response.
func get(t *testing.T, srv *httptest.Server, method string) string {
	t.Helper()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	io.WriteString(conn, method+" "+Path+" HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	b, _ := io.ReadAll(bufio.NewReader(conn))
	return string(b)
}

func TestRelayHTTPSRedirect(t *testing.T) {
	audio := strings.Repeat("ID3-mp3-frames", 1000)
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Icy-MetaData") != "" {
			t.Error("relay asked for icy metadata")
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		io.WriteString(w, audio)
	}))
	defer up.Close()
	// Plain http that redirects to https, as many stations do.
	redir := httptest.NewServer(http.RedirectHandler(up.URL+"/live", http.StatusMovedPermanently))
	defer redir.Close()

	var log strings.Builder
	srv := httptest.NewServer(Handler(HTTPSource{URL: redir.URL, Client: up.Client()}, &log))
	defer srv.Close()

	resp := get(t, srv, "GET")
	head, body, ok := strings.Cut(resp, "\r\n\r\n")
	if !ok {
		t.Fatalf("no header end in %q", resp)
	}
	if !strings.HasPrefix(head, "HTTP/1.0 200 OK") || !strings.Contains(head, "Content-Type: audio/mpeg") {
		t.Errorf("header %q", head)
	}
	if strings.Contains(strings.ToLower(head), "transfer-encoding") || strings.Contains(strings.ToLower(head), "content-length") {
		t.Errorf("header must not be chunked or sized: %q", head)
	}
	if body != audio {
		t.Errorf("body %d bytes, want %d", len(body), len(audio))
	}

	if resp := get(t, srv, "HEAD"); !strings.HasSuffix(resp, "\r\n\r\n") || !strings.HasPrefix(resp, "HTTP/1.0 200 OK") {
		t.Errorf("HEAD %q", resp)
	}
}

func TestRelayUpstreamErrorAndAACWarning(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/aacp")
		io.WriteString(w, "aac")
	}))
	defer up.Close()

	var log strings.Builder
	srv := httptest.NewServer(Handler(HTTPSource{URL: up.URL + "/gone", Client: up.Client()}, &log))
	if resp := get(t, srv, "GET"); !strings.HasPrefix(resp, "HTTP/1.1 502") {
		t.Errorf("upstream 404: %q", resp)
	}
	srv.Close()

	srv = httptest.NewServer(Handler(HTTPSource{URL: up.URL + "/aac", Client: up.Client()}, &log))
	defer srv.Close()
	if resp := get(t, srv, "GET"); !strings.Contains(resp, "Content-Type: audio/aacp") {
		t.Errorf("aac: %q", resp)
	}
	if !strings.Contains(log.String(), "does not play AAC") {
		t.Errorf("no AAC warning in log %q", log.String())
	}
}

func TestContentType(t *testing.T) {
	for in, want := range map[string]string{
		"": "audio/mpeg", "application/octet-stream": "audio/mpeg",
		"audio/mpeg": "audio/mpeg", "audio/x-ms-wma": "audio/x-ms-wma",
	} {
		if got := ContentType(in); got != want {
			t.Errorf("ContentType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLocalIP(t *testing.T) {
	ip, err := LocalIP("127.0.0.1")
	if err != nil || ip != "127.0.0.1" {
		t.Errorf("LocalIP = %q, %v", ip, err)
	}
}

// errSource is a Source whose Open always fails.
type errSource struct{ err error }

func (s errSource) Open(context.Context) (io.ReadCloser, string, error) { return nil, "", s.err }

func TestHandlerSourceError(t *testing.T) {
	var log strings.Builder
	srv := httptest.NewServer(Handler(errSource{errors.New("boom")}, &log))
	defer srv.Close()
	if resp := get(t, srv, "GET"); !strings.HasPrefix(resp, "HTTP/1.1 502") {
		t.Errorf("response %q", resp)
	}
	if !strings.Contains(log.String(), "boom") {
		t.Errorf("log %q", log.String())
	}
}
