package relay

import (
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// IsYouTube reports whether u is an http(s) URL on youtube.com (any
// subdomain, e.g. www., m., music.) or youtu.be.
func IsYouTube(u string) bool {
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	if s := strings.ToLower(p.Scheme); s != "http" && s != "https" {
		return false
	}
	h := strings.ToLower(p.Hostname())
	return h == "youtube.com" || strings.HasSuffix(h, ".youtube.com") || h == "youtu.be"
}

// CookieBrowsers are the browsers yt-dlp can read cookies from.
var CookieBrowsers = []string{"brave", "chrome", "chromium", "edge", "firefox", "opera", "safari", "vivaldi", "whale"}

// CheckCookiesBrowser checks a --cookies-from-browser value: a browser yt-dlp
// knows, optionally followed by yt-dlp's +KEYRING or :PROFILE suffix.
func CheckCookiesBrowser(s string) error {
	name := strings.ToLower(s)
	if i := strings.IndexAny(name, "+:"); i >= 0 {
		name = name[:i]
	}
	if !slices.Contains(CookieBrowsers, name) {
		return fmt.Errorf("unknown browser %q for cookies; use one of %s", s, strings.Join(CookieBrowsers, ", "))
	}
	return nil
}

// YouTubeSource is a PipeSource that extracts u's audio with yt-dlp and
// converts it to MP3 with ffmpeg. It fails if either tool is not on PATH.
// If cookiesBrowser is set, yt-dlp signs in with that browser's YouTube
// cookies, which YouTube may demand ("Sign in to confirm you're not a bot").
// yt-dlp uses IPv4 only: where IPv6 to YouTube's media servers is broken,
// downloads otherwise hang.
//
// Only one video plays, even for a playlist URL. The output is not paced:
// the receiver reading at playback speed throttles the pipeline.
func YouTubeSource(u, cookiesBrowser string, log io.Writer) (PipeSource, error) {
	ytdlp, err := lookTool("yt-dlp")
	if err != nil {
		return PipeSource{}, err
	}
	ffmpeg, err := lookTool("ffmpeg")
	if err != nil {
		return PipeSource{}, err
	}
	// Bounded retries: by default yt-dlp retries a failing download for
	// minutes, longer than the receiver waits. Warnings (retries, a missing
	// JS runtime) and step messages stay on, so the log says why a video
	// does not play.
	yt := []string{ytdlp, "--no-progress", "--force-ipv4", "--retries", "2", "--fragment-retries", "2", "--socket-timeout", "10"}
	if cookiesBrowser != "" {
		yt = append(yt, "--cookies-from-browser", cookiesBrowser)
	}
	yt = append(yt, "--no-playlist", "--playlist-items", "1", "-f", "bestaudio/best", "-o", "-", "--", u)
	return PipeSource{
		Cmds: [][]string{
			yt,
			{ffmpeg, "-hide_banner", "-loglevel", "error", "-i", "pipe:0", "-vn",
				"-ac", "2", "-ar", "44100", "-c:a", "libmp3lame", "-b:a", "192k", "-f", "mp3", "pipe:1"},
		},
		ContentType:      "audio/mpeg",
		Log:              log,
		FirstByteTimeout: 30 * time.Second,
	}, nil
}

func lookTool(name string) (string, error) {
	p, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("%s not found on PATH (install it, e.g. \"brew install %s\")", name, name)
	}
	return p, nil
}
