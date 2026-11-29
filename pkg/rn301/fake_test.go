package rn301

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// reply is one canned HTTP response from the fake receiver.
type reply struct {
	status int
	body   string
}

type rule struct {
	match   string
	replies []reply
	next    int
}

type request struct {
	Path   string
	Header http.Header
	Body   string
}

// fake is a scripted stand-in for the receiver (both the YNC and AVTransport
// endpoints). Rules match a substring of the request body; the most recently
// registered matching rule wins, so tests can override defaults.
type fake struct {
	t     *testing.T
	srv   *httptest.Server
	mu    sync.Mutex
	rules []*rule
	reqs  []request
	slept []time.Duration
}

func newFake(t *testing.T) *fake {
	t.Helper()
	f := &fake{t: t}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fake) handle(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	body := string(b)
	f.mu.Lock()
	f.reqs = append(f.reqs, request{Path: r.URL.Path, Header: r.Header.Clone(), Body: body})
	var rp *reply
	for i := len(f.rules) - 1; i >= 0; i-- {
		ru := f.rules[i]
		if strings.Contains(body, ru.match) {
			idx := ru.next
			if idx >= len(ru.replies) {
				idx = len(ru.replies) - 1
			} else {
				ru.next++
			}
			rp = &ru.replies[idx]
			break
		}
	}
	f.mu.Unlock()
	if rp == nil {
		f.t.Errorf("fake: no rule matches request body %q", body)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(rp.status)
	io.WriteString(w, rp.body)
}

// on registers a reply returned every time the body contains match.
func (f *fake) on(match string, status int, body string) {
	f.seq(match, reply{status, body})
}

// seq registers replies returned in order; the last one repeats.
func (f *fake) seq(match string, replies ...reply) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rules = append(f.rules, &rule{match: match, replies: replies})
}

// ok returns a 200 reply with the given body.
func ok(body string) reply { return reply{200, body} }

func (f *fake) requests() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]request(nil), f.reqs...)
}

// bodies returns the request bodies that contain substr.
func (f *fake) bodies(substr string) []string {
	var out []string
	for _, r := range f.requests() {
		if strings.Contains(r.Body, substr) {
			out = append(out, r.Body)
		}
	}
	return out
}

func (f *fake) totalSlept() time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	var d time.Duration
	for _, s := range f.slept {
		d += s
	}
	return d
}

func (f *fake) sleeps() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration(nil), f.slept...)
}

// client returns a Client wired to the fake with an instant, recording sleep.
func (f *fake) client(opts ...Option) *Client {
	base := []Option{
		WithEndpoints(f.srv.URL+"/YamahaRemoteControl/ctrl", f.srv.URL+"/AVTransport/ctrl"),
		WithSleep(func(ctx context.Context, d time.Duration) error {
			f.mu.Lock()
			f.slept = append(f.slept, d)
			f.mu.Unlock()
			return ctx.Err()
		}),
	}
	return New("unused", append(base, opts...)...)
}

// fixture reads testdata/<name>.
func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ync wraps an inner fragment in a YNC reply with the given RC.
func ync(rc string, inner string) string {
	return `<YAMAHA_AV rsp="GET" RC="` + rc + `">` + inner + `</YAMAHA_AV>`
}

func mustKind(t *testing.T, err error, kind ErrorKind) *Error {
	t.Helper()
	e, isErr := err.(*Error)
	if !isErr {
		t.Fatalf("want *Error kind %s, got %T %v", kind, err, err)
	}
	if e.Kind != kind {
		t.Fatalf("want kind %s, got %s (%v)", kind, e.Kind, e)
	}
	return e
}
