// Package relay serves an audio stream that the receiver cannot fetch itself
// (https, or http that redirects to https) as plain http on the LAN.
//
// The response is written as HTTP/1.0 with no Content-Length, so the body is
// never chunked: the R-N301's renderer does not play chunked streams.
package relay

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// Path is where the relayed stream is served.
const Path = "/stream"

// Client returns an HTTP client for the upstream stream: it follows redirects
// and bounds connecting and the response headers, but not the body, which is
// endless for a live stream.
func Client() *http.Client {
	return &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	}}
}

// Source opens the audio for one receiver connection.
type Source interface {
	// Open starts the audio. contentType is what the relay announces. The
	// caller closes body.
	Open(ctx context.Context) (body io.ReadCloser, contentType string, err error)
}

// HTTPSource fetches URL with Client.
type HTTPSource struct {
	URL    string
	Client *http.Client
}

// Open requests the stream; a non-2xx answer is an error.
func (s HTTPSource) Open(ctx context.Context) (io.ReadCloser, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return nil, "", err
	}
	// Some stream servers refuse unknown clients. No Icy-MetaData header,
	// so the server does not interleave metadata into the audio.
	req.Header.Set("User-Agent", "Mozilla/5.0 (yamaha-np relay)")
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode/100 != 2 {
		resp.Body.Close()
		return nil, "", fmt.Errorf("upstream answered %s", resp.Status)
	}
	return resp.Body, ContentType(resp.Header.Get("Content-Type")), nil
}

// Handler relays src to every client that requests Path. Each client gets its
// own Open of src. Events are logged as lines to log.
func Handler(src Source, log io.Writer) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(Path, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(log, "relay: %s %s from %s\n", r.Method, r.URL.Path, r.RemoteAddr)
		body, ct, err := src.Open(r.Context())
		if err != nil {
			fmt.Fprintf(log, "relay: upstream: %v\n", err)
			http.Error(w, "upstream: "+err.Error(), http.StatusBadGateway)
			return
		}
		defer body.Close()
		if strings.Contains(ct, "aac") {
			fmt.Fprintf(log, "relay: warning: upstream is %s; the receiver does not play AAC\n", ct)
		}

		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer conn.Close()
		fmt.Fprintf(buf, "HTTP/1.0 200 OK\r\nContent-Type: %s\r\nCache-Control: no-cache\r\nConnection: close\r\n\r\n", ct)
		if err := buf.Flush(); err != nil || r.Method == http.MethodHead {
			return
		}
		n, err := io.Copy(conn, body)
		fmt.Fprintf(log, "relay: %s done after %d bytes (%v)\n", r.RemoteAddr, n, err)
	})
	return mux
}

// ContentType is the type to announce for an upstream Content-Type: missing
// or generic types become audio/mpeg, which the receiver expects.
func ContentType(upstream string) string {
	ct := strings.TrimSpace(upstream)
	if ct == "" || strings.HasPrefix(ct, "application/octet-stream") {
		return "audio/mpeg"
	}
	return ct
}

// LocalIP returns this machine's address on the route to host (the
// receiver), so the receiver can reach the relay. No packet is sent.
func LocalIP(host string) (string, error) {
	conn, err := net.Dial("udp", net.JoinHostPort(host, "9"))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP.String(), nil
}
