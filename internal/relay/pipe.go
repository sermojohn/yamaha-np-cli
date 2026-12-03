package relay

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// PipeSource runs Cmds as a pipeline (each one's stdout feeds the next one's
// stdin) and serves the last command's stdout as ContentType.
type PipeSource struct {
	Cmds        [][]string // argv per command; at least one
	ContentType string
	Log         io.Writer // each command's stderr, line by line, prefixed "<argv[0]>: "
	// FirstByteTimeout, if set, bounds the wait for the first output byte:
	// after it the pipeline is killed and Open fails.
	FirstByteTimeout time.Duration
}

// Open starts the pipeline and waits for its first output byte, so a
// pipeline that fails before producing audio (an unavailable video) is an
// error rather than an empty stream. Closing the body kills the pipeline.
func (p PipeSource) Open(ctx context.Context) (io.ReadCloser, string, error) {
	if len(p.Cmds) == 0 {
		return nil, "", errors.New("pipe source: no commands")
	}
	log := p.Log
	if log == nil {
		log = io.Discard
	}
	pl := &pipeline{}
	// Pipe ends the children own once started. The parent must close its
	// copies, or a reader never sees EOF when the writer exits.
	var parentEnds []*os.File
	closeEnds := func() {
		for _, f := range parentEnds {
			f.Close()
		}
		parentEnds = nil
	}
	defer closeEnds()
	for i, argv := range p.Cmds {
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		tail := &stderrTail{prefix: filepath.Base(argv[0]) + ": ", log: log}
		cmd.Stderr = tail
		ownGroup(cmd)
		cmd.Cancel = func() error { killTree(cmd); return nil }
		// If a process outlives the kill and still holds a pipe, Wait gives
		// up on the pipe after this long instead of blocking forever.
		cmd.WaitDelay = 2 * time.Second
		pl.cmds = append(pl.cmds, cmd)
		pl.tails = append(pl.tails, tail)
		if i > 0 {
			r, w, err := os.Pipe()
			if err != nil {
				pl.kill()
				return nil, "", err
			}
			pl.cmds[i-1].Stdout = w
			cmd.Stdin = r
			parentEnds = append(parentEnds, r, w)
		}
	}
	out, err := pl.cmds[len(pl.cmds)-1].StdoutPipe()
	if err != nil {
		return nil, "", err
	}
	for i, cmd := range pl.cmds {
		if err := cmd.Start(); err != nil {
			pl.cmds = pl.cmds[:i] // only the started ones
			pl.kill()
			return nil, "", fmt.Errorf("%s: %w", p.Cmds[i][0], err)
		}
	}
	closeEnds()
	pl.r = bufio.NewReader(out)
	var timedOut atomic.Bool
	if p.FirstByteTimeout > 0 {
		t := time.AfterFunc(p.FirstByteTimeout, func() { timedOut.Store(true); pl.kill() })
		defer t.Stop()
	}
	if _, err := pl.r.Peek(1); err != nil {
		if timedOut.Load() {
			return nil, "", pl.timeout(p.FirstByteTimeout)
		}
		return nil, "", pl.failure(err)
	}
	return pl, p.ContentType, nil
}

// pipeline is the running commands; it reads the last one's stdout.
type pipeline struct {
	cmds  []*exec.Cmd
	tails []*stderrTail
	r     *bufio.Reader
	once  sync.Once
	errs  []error // Wait results, set by kill
}

func (pl *pipeline) Read(b []byte) (int, error) { return pl.r.Read(b) }

// Close kills the commands that are still running, with any processes
// they started, and reaps them all.
func (pl *pipeline) Close() error {
	pl.kill()
	return nil
}

func (pl *pipeline) kill() {
	pl.once.Do(func() {
		for _, c := range pl.cmds {
			killTree(c)
		}
		for _, c := range pl.cmds {
			pl.errs = append(pl.errs, c.Wait())
		}
	})
}

// failure reaps the pipeline after it produced no output and describes why,
// preferring the first command that failed with a message on stderr.
func (pl *pipeline) failure(readErr error) error {
	pl.kill()
	first := -1
	for i, err := range pl.errs {
		if err == nil {
			continue
		}
		if pl.tails[i].lastLine() != "" {
			return fmt.Errorf("%s%v: %s", pl.tails[i].prefix, err, pl.tails[i].lastLine())
		}
		if first < 0 {
			first = i
		}
	}
	if first >= 0 {
		return fmt.Errorf("%s%v", pl.tails[first].prefix, pl.errs[first])
	}
	last := pl.tails[len(pl.tails)-1]
	return fmt.Errorf("%sno output (%v)", last.prefix, readErr)
}

// timeout describes a pipeline killed for producing no output in d, with
// the first command's last stderr line that says why (yt-dlp retrying).
func (pl *pipeline) timeout(d time.Duration) error {
	pl.kill()
	for _, t := range pl.tails {
		if l := t.lastLine(); l != "" {
			return fmt.Errorf("%sno audio after %v: %s", t.prefix, d, l)
		}
	}
	return fmt.Errorf("%sno audio after %v", pl.tails[0].prefix, d)
}

// stderrTail forwards a command's stderr to log, one prefixed line at a
// time, and remembers the last non-empty line.
type stderrTail struct {
	prefix string
	log    io.Writer
	mu     sync.Mutex
	buf    []byte
	last   string
}

func (s *stderrTail) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buf = append(s.buf, p...)
	for {
		i := bytes.IndexByte(s.buf, '\n')
		if i < 0 {
			break
		}
		s.line(string(bytes.TrimRight(s.buf[:i], "\r")))
		s.buf = s.buf[i+1:]
	}
	return len(p), nil
}

func (s *stderrTail) line(l string) {
	if l == "" {
		return
	}
	s.last = l
	fmt.Fprintf(s.log, "%s%s\n", s.prefix, l)
}

// lastLine is the last non-empty line, including an unterminated one.
func (s *stderrTail) lastLine() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.buf) > 0 {
		s.line(string(s.buf))
		s.buf = nil
	}
	return s.last
}
