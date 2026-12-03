package relay

import (
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeTools writes executable shell scripts named after the map keys into a
// temp dir and makes that dir the whole PATH.
func fakeTools(t *testing.T, scripts map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/bin:/usr/bin")
}

func TestIsYouTube(t *testing.T) {
	for u, want := range map[string]bool{
		"https://www.youtube.com/watch?v=abc":   true,
		"https://youtube.com/watch?v=abc":       true,
		"https://m.youtube.com/watch?v=abc":     true,
		"https://music.youtube.com/watch?v=abc": true,
		"https://youtu.be/abc":                  true,
		"http://youtu.be/abc":                   true,
		"HTTPS://WWW.YOUTUBE.COM/watch?v=abc":   true,
		"https://example.com/live.mp3":          false,
		"https://notyoutube.com/x":              false,
		"https://youtube.com.evil.example/x":    false,
		"ftp://youtube.com/x":                   false,
		"not a url":                             false,
	} {
		if got := IsYouTube(u); got != want {
			t.Errorf("IsYouTube(%q) = %v, want %v", u, got, want)
		}
	}
}

func TestYouTubeSourceArgs(t *testing.T) {
	fakeTools(t, map[string]string{"yt-dlp": "exit 0", "ffmpeg": "exit 0"})
	src, err := YouTubeSource("https://youtu.be/abc", "", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(src.Cmds) != 2 || src.ContentType != "audio/mpeg" {
		t.Fatalf("source %+v", src)
	}
	yt := strings.Fields("--no-progress --force-ipv4 --retries 2 --fragment-retries 2 --socket-timeout 10 --no-playlist --playlist-items 1 -f bestaudio/best -o - -- https://youtu.be/abc")
	if filepath.Base(src.Cmds[0][0]) != "yt-dlp" || !slices.Equal(src.Cmds[0][1:], yt) {
		t.Errorf("yt-dlp argv %q", src.Cmds[0])
	}
	ff := strings.Fields("-hide_banner -loglevel error -i pipe:0 -vn -ac 2 -ar 44100 -c:a libmp3lame -b:a 192k -f mp3 pipe:1")
	if filepath.Base(src.Cmds[1][0]) != "ffmpeg" || !slices.Equal(src.Cmds[1][1:], ff) {
		t.Errorf("ffmpeg argv %q", src.Cmds[1])
	}
	if src.FirstByteTimeout != 30*time.Second {
		t.Errorf("FirstByteTimeout %v", src.FirstByteTimeout)
	}
}

func TestYouTubeSourceMissingTool(t *testing.T) {
	fakeTools(t, map[string]string{"ffmpeg": "exit 0"})
	if _, err := YouTubeSource("https://youtu.be/abc", "", io.Discard); err == nil || err.Error() != `yt-dlp not found on PATH (install it, e.g. "brew install yt-dlp")` {
		t.Errorf("no yt-dlp: %v", err)
	}
	fakeTools(t, map[string]string{"yt-dlp": "exit 0"})
	if _, err := YouTubeSource("https://youtu.be/abc", "", io.Discard); err == nil || err.Error() != `ffmpeg not found on PATH (install it, e.g. "brew install ffmpeg")` {
		t.Errorf("no ffmpeg: %v", err)
	}
}

func TestYouTubeSourceThroughHandler(t *testing.T) {
	fakeTools(t, map[string]string{"yt-dlp": "printf webm-bytes", "ffmpeg": "tr a-z A-Z"})
	src, err := YouTubeSource("https://youtu.be/abc", "", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var log lockedBuf
	srv := httptest.NewServer(Handler(src, &log))
	defer srv.Close()
	for i := 0; i < 2; i++ { // every connection gets the whole audio
		head, body, _ := strings.Cut(get(t, srv, "GET"), "\r\n\r\n")
		if body != "WEBM-BYTES" || !strings.Contains(head, "Content-Type: audio/mpeg") {
			t.Errorf("GET %d: %q %q", i, head, body)
		}
	}

	fakeTools(t, map[string]string{"yt-dlp": "echo 'ERROR: Private video' >&2; exit 1", "ffmpeg": "cat"})
	src, err = YouTubeSource("https://youtu.be/abc", "", &log)
	if err != nil {
		t.Fatal(err)
	}
	srv2 := httptest.NewServer(Handler(src, &log))
	defer srv2.Close()
	if resp := get(t, srv2, "GET"); !strings.HasPrefix(resp, "HTTP/1.1 502") {
		t.Errorf("private video: %q", resp)
	}
	if !strings.Contains(log.String(), "Private video") {
		t.Errorf("log %q", log.String())
	}
}

func TestYouTubeSourceCookies(t *testing.T) {
	fakeTools(t, map[string]string{"yt-dlp": "exit 0", "ffmpeg": "exit 0"})
	src, err := YouTubeSource("https://youtu.be/abc", "firefox", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Fields("--no-progress --force-ipv4 --retries 2 --fragment-retries 2 --socket-timeout 10 --cookies-from-browser firefox --no-playlist --playlist-items 1 -f bestaudio/best -o - -- https://youtu.be/abc")
	if !slices.Equal(src.Cmds[0][1:], want) {
		t.Errorf("yt-dlp argv %q", src.Cmds[0])
	}
}

func TestCheckCookiesBrowser(t *testing.T) {
	for _, ok := range []string{"firefox", "chrome", "safari", "brave", "edge", "chromium", "opera", "vivaldi", "whale", "Chrome", "chrome:Profile 1", "chrome+basictext"} {
		if err := CheckCookiesBrowser(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "netscape", "-v", "fire fox"} {
		err := CheckCookiesBrowser(bad)
		if err == nil || !strings.Contains(err.Error(), "brave, chrome, chromium, edge, firefox, opera, safari, vivaldi, whale") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
