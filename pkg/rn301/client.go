// Package rn301 is a client for the Yamaha R-N301 network receiver's HTTP
// control API (YNC XML on port 80) and its UPnP AVTransport renderer
// (SOAP on port 8080). See docs/yamaha-rn301-api.md for the protocol.
//
// Methods handle the receiver's documented timing quirks (waits after power
// on and input switches, menu ready polling, retrying RC 4) unless the client
// was created WithNoWait.
package rn301

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	rc4RetryStep  = 250 * time.Millisecond
	rc4RetryLimit = 2 * time.Second
	xmlContent    = `text/xml; charset="utf-8"`
)

// Client talks to one receiver. It is safe for sequential use; methods that
// wait do so with the client's sleep function.
type Client struct {
	yncURL string
	avtURL string
	http   *http.Client
	noWait bool
	sleepf func(ctx context.Context, d time.Duration) error
}

// Option configures a Client.
type Option func(*Client)

// New returns a client for the receiver at host (IP or hostname).
func New(host string, opts ...Option) *Client {
	c := &Client{
		yncURL: "http://" + host + "/YamahaRemoteControl/ctrl",
		avtURL: "http://" + net.JoinHostPort(host, "8080") + "/AVTransport/ctrl",
		http:   &http.Client{Timeout: 5 * time.Second},
		sleepf: realSleep,
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// WithTimeout sets the per-request HTTP timeout (default 5s).
func WithTimeout(d time.Duration) Option { return func(c *Client) { c.http.Timeout = d } }

// WithNoWait disables all built-in waits, polls and retries.
func WithNoWait() Option { return func(c *Client) { c.noWait = true } }

// WithEndpoints overrides the YNC and AVTransport URLs.
func WithEndpoints(yncURL, avtURL string) Option {
	return func(c *Client) { c.yncURL, c.avtURL = yncURL, avtURL }
}

// WithSleep replaces the function used for every wait (tests use a fake clock).
func WithSleep(f func(ctx context.Context, d time.Duration) error) Option {
	return func(c *Client) { c.sleepf = f }
}

func realSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// sleep waits d unless the client is in no-wait mode.
func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if c.noWait || d <= 0 {
		return nil
	}
	return c.sleepf(ctx, d)
}

// Get sends a YNC GET with fragment inside <YAMAHA_AV> and returns the reply.
func (c *Client) Get(ctx context.Context, fragment string) ([]byte, error) {
	return c.call(ctx, "GET", fragment)
}

// Put sends a YNC PUT with fragment inside <YAMAHA_AV> and returns the reply.
func (c *Client) Put(ctx context.Context, fragment string) ([]byte, error) {
	return c.call(ctx, "PUT", fragment)
}

// call is do plus RC→error mapping and the RC 4 retry.
func (c *Client) call(ctx context.Context, cmd, fragment string) ([]byte, error) {
	var waited time.Duration
	for {
		rc, body, err := c.do(ctx, cmd, fragment)
		if err != nil {
			return nil, err
		}
		if rc == 0 {
			return body, nil
		}
		if rc == 4 && !c.noWait && waited < rc4RetryLimit {
			if err := c.sleep(ctx, rc4RetryStep); err != nil {
				return nil, err
			}
			waited += rc4RetryStep
			continue
		}
		return nil, rcError(rc)
	}
}

// do sends one YNC request and returns the RC and raw body. RC≠0 is not an error.
func (c *Client) do(ctx context.Context, cmd, fragment string) (int, []byte, error) {
	payload := `<?xml version="1.0" encoding="utf-8"?><YAMAHA_AV cmd="` + cmd + `">` + fragment + `</YAMAHA_AV>`
	body, status, err := c.post(ctx, c.yncURL, payload, nil)
	if err != nil {
		return 0, nil, err
	}
	switch {
	case status == http.StatusBadRequest:
		return 0, nil, errorf(KindUnsupported, "receiver rejected the command (HTTP 400): not available on the current input")
	case status != http.StatusOK:
		return 0, nil, errorf(KindProtocol, "receiver answered HTTP %d", status)
	}
	rc, err := parseRC(body)
	if err != nil {
		return 0, nil, err
	}
	return rc, body, nil
}

// post sends payload and returns the body and status. Transport failures
// become KindNetwork.
func (c *Client) post(ctx context.Context, url, payload string, header map[string]string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(payload))
	if err != nil {
		return nil, 0, errorf(KindUsage, "bad receiver address: %v", err)
	}
	req.Header.Set("Content-Type", xmlContent)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, networkErr(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, networkErr(err)
	}
	return body, resp.StatusCode, nil
}

func networkErr(err error) *Error {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return errorf(KindNetwork, "timeout talking to receiver: %v", err)
	}
	return errorf(KindNetwork, "cannot reach receiver: %v", err)
}

// parseRC reads the RC attribute of the root element.
func parseRC(body []byte) (int, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	for {
		tok, err := dec.Token()
		if err != nil {
			return 0, errorf(KindProtocol, "unreadable reply from receiver: %v", err)
		}
		if se, isStart := tok.(xml.StartElement); isStart {
			for _, a := range se.Attr {
				if a.Name.Local == "RC" {
					rc, err := strconv.Atoi(a.Value)
					if err != nil {
						return 0, errorf(KindProtocol, "bad RC %q in reply", a.Value)
					}
					return rc, nil
				}
			}
			return 0, errorf(KindProtocol, "reply has no RC attribute")
		}
	}
}

// unmarshal decodes a YNC reply into v, mapping decode errors to KindProtocol.
func unmarshal(body []byte, v any) error {
	if err := xml.Unmarshal(body, v); err != nil {
		return errorf(KindProtocol, "unexpected reply from receiver: %v", err)
	}
	return nil
}

