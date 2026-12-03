package relay

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// lockedBuf is a strings.Builder safe for concurrent writers.
type lockedBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestPipeSourceChains(t *testing.T) {
	p := PipeSource{Cmds: [][]string{{"sh", "-c", "printf hello"}, {"tr", "a-z", "A-Z"}}, ContentType: "audio/mpeg", Log: io.Discard}
	body, ct, err := p.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(body)
	if err != nil || string(b) != "HELLO" || ct != "audio/mpeg" {
		t.Errorf("got %q %q %v", b, ct, err)
	}
	if err := body.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func TestPipeSourceFailsBeforeOutput(t *testing.T) {
	var log lockedBuf
	p := PipeSource{Cmds: [][]string{{"sh", "-c", "echo 'ERROR: Video unavailable' >&2; exit 1"}, {"cat"}}, ContentType: "audio/mpeg", Log: &log}
	body, _, err := p.Open(context.Background())
	if err == nil {
		body.Close()
		t.Fatal("Open succeeded")
	}
	if !strings.Contains(err.Error(), "Video unavailable") {
		t.Errorf("error %v", err)
	}
	if !strings.Contains(log.String(), "sh: ERROR: Video unavailable") {
		t.Errorf("log %q", log.String())
	}
}

func TestPipeSourceCloseKills(t *testing.T) {
	p := PipeSource{Cmds: [][]string{{"yes"}, {"cat"}}, ContentType: "audio/mpeg", Log: io.Discard}
	body, _, err := p.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(body, make([]byte, 1024)); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { body.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return")
	}
	body.Close() // second Close must be safe
}

func TestPipeSourceMissingBinary(t *testing.T) {
	p := PipeSource{Cmds: [][]string{{"sh", "-c", "yes"}, {"no-such-tool-xyz"}}, ContentType: "audio/mpeg", Log: io.Discard}
	done := make(chan error, 1)
	go func() {
		body, _, err := p.Open(context.Background())
		if err == nil {
			body.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "no-such-tool-xyz") {
			t.Errorf("error %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Open hung")
	}
}

// A command that forks (yt-dlp runs ffmpeg for live streams) must not leave
// its children running, nor make Close wait for them.
func TestPipeSourceCloseKillsGrandchildren(t *testing.T) {
	marker := fmt.Sprintf("yamaha-np-grandchild-%d-%d", os.Getpid(), time.Now().UnixNano())
	p := PipeSource{Cmds: [][]string{{"sh", "-c", sleeper(marker) + " & yes"}, {"cat"}}, ContentType: "audio/mpeg", Log: io.Discard}
	body, _, err := p.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(body, make([]byte, 1024)); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { body.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not return")
	}
	time.Sleep(100 * time.Millisecond)
	if out, err := exec.Command("pgrep", "-f", marker).Output(); err == nil {
		exec.Command("pkill", "-f", marker).Run()
		t.Fatalf("grandchild still running: %s", out)
	}
}

// Cancelling Open's context (the relay shutting down) kills the pipeline,
// children included: they are in their own process group, so Ctrl-C at the
// terminal does not reach them.
func TestPipeSourceCancelKillsTree(t *testing.T) {
	marker := fmt.Sprintf("yamaha-np-cancel-%d-%d", os.Getpid(), time.Now().UnixNano())
	ctx, cancel := context.WithCancel(context.Background())
	p := PipeSource{Cmds: [][]string{{"sh", "-c", sleeper(marker) + " & yes"}, {"cat"}}, ContentType: "audio/mpeg", Log: io.Discard}
	body, _, err := p.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	cancel()
	done := make(chan error, 1)
	go func() { _, err := io.Copy(io.Discard, body); done <- err }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("body did not end after cancel")
	}
	if out, err := exec.Command("pgrep", "-f", marker).Output(); err == nil {
		exec.Command("pkill", "-f", marker).Run()
		t.Fatalf("still running after cancel: %s", out)
	}
}

// sleeper is a shell command for a process that runs until killed, has
// marker in its command line, and never writes to its stdout: unlike a
// writer, it does not die of SIGPIPE when the pipeline's reader goes away.
func sleeper(marker string) string {
	return "sh -c 'while :; do sleep 1; done # " + marker + "'"
}

// A pipeline stuck before its first byte (yt-dlp retrying a download) is
// killed after FirstByteTimeout and reported with its last stderr line, so
// the receiver gets a 502 instead of waiting forever.
func TestPipeSourceFirstByteTimeout(t *testing.T) {
	marker := fmt.Sprintf("yamaha-np-firstbyte-%d-%d", os.Getpid(), time.Now().UnixNano())
	p := PipeSource{
		Cmds:             [][]string{{"sh", "-c", "echo 'Got error: Connection reset. Retrying (1/10)...' >&2; " + sleeper(marker)}, {"cat"}},
		ContentType:      "audio/mpeg",
		Log:              io.Discard,
		FirstByteTimeout: 300 * time.Millisecond,
	}
	start := time.Now()
	body, _, err := p.Open(context.Background())
	if err == nil {
		body.Close()
		t.Fatal("Open succeeded")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("Open took %v", d)
	}
	if !strings.Contains(err.Error(), "no audio after 300ms") || !strings.Contains(err.Error(), "Retrying (1/10)") {
		t.Errorf("error %v", err)
	}
	if out, err := exec.Command("pgrep", "-f", marker).Output(); err == nil {
		exec.Command("pkill", "-f", marker).Run()
		t.Fatalf("still running after timeout: %s", out)
	}
}
