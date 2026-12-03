package relay

import (
	"fmt"
	"io"
	"net/url"
	"os/exec"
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

// YouTubeSource is a PipeSource that extracts u's audio with yt-dlp and
// converts it to MP3 with ffmpeg. It fails if either tool is not on PATH.
//
// Only one video plays, even for a playlist URL. The output is not paced:
// the receiver reading at playback speed throttles the pipeline.
func YouTubeSource(u string, log io.Writer) (PipeSource, error) {
	ytdlp, err := lookTool("yt-dlp")
	if err != nil {
		return PipeSource{}, err
	}
	ffmpeg, err := lookTool("ffmpeg")
	if err != nil {
		return PipeSource{}, err
	}
	return PipeSource{
		Cmds: [][]string{
			// Bounded retries: by default yt-dlp retries a failing download
			// for minutes, longer than the receiver waits. Warnings (retries,
			// a missing JS runtime) and step messages stay on, so the log says
			// why a video does not play.
			{ytdlp, "--no-progress", "--retries", "2", "--fragment-retries", "2", "--socket-timeout", "10", "--no-playlist", "--playlist-items", "1",
				"-f", "bestaudio/best", "-o", "-", "--", u},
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
