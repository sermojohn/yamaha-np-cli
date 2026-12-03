package cli

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sermojohn/yamaha-np-cli/internal/relay"
	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
	"github.com/spf13/cobra"
)

// relayCmd builds "stream relay": serve an https (or redirecting) stream as
// plain http on the LAN, so the receiver's renderer can play it.
func (a *app) relayCmd() *cobra.Command {
	var listen, title, cookies string
	var play bool
	cmd := &cobra.Command{
		Use: "relay <URL|name>", Short: "Serve an https stream or a YouTube video to the receiver as plain http",
		Long: `Relay a stream the receiver cannot fetch itself (an https URL, or an
http URL that redirects to https) as plain http on this machine. The
argument is a URL if it contains "://", otherwise a saved station name.

The relay listens on --listen (default :8000) and serves the stream at
/stream, without chunked encoding, announcing audio/mpeg when the source
gives no audio type. Each connection fetches the source afresh. It runs
until interrupted (Ctrl-C) and logs connections to stderr.

On start it prints {"relaying":<source>,"url":<relay URL>}. The relay URL
uses this machine's address on the route to the receiver (any LAN address
if no receiver address is known). With --play it also plays the relay URL
on the receiver, as "stream play" does, and adds "state" to the output.

The relay does not convert formats: the source must be MP3, WMA or LPCM
(it warns about AAC). This machine must stay on and reachable from the
receiver; allow incoming connections if the firewall asks.

YouTube links (youtube.com, youtu.be) are played as audio: the relay
extracts the audio with yt-dlp and converts it to MP3 with ffmpeg, so both
must be installed. Each connection starts the video from the beginning;
there is no seeking, and a playlist link plays only its first video. The
default title is "YouTube". yt-dlp uses IPv4 only.

If YouTube answers "Sign in to confirm you're not a bot", pass
--cookies-from-browser with a browser where you are signed in to YouTube
(macOS may ask once for Keychain access). It is saved in the config file
and used by later runs; --cookies-from-browser none stops using cookies.`,
		Example: "  yamaha-np stream relay 'https://example.com/live.mp3' --play --title 'My Station'\n" +
			"  yamaha-np stream relay 'https://example.com/live.mp3' --listen :9000\n" +
			"  yamaha-np stream relay 'https://www.youtube.com/watch?v=VIDEO' --play\n" +
			"  yamaha-np stream play 'http://192.168.1.20:9000/stream'",
		Args: args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, argv []string) error {
			if cmd.Flags().Changed("cookies-from-browser") {
				if err := a.saveCookiesBrowser(cookies); err != nil {
					return err
				}
			}
			src, srcURL, name, err := a.relaySource(argv[0])
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("title") {
				name = title
			}

			// Find the receiver before listening: --play needs it, and the
			// relay URL uses the address on the route to it.
			host, hostErr := a.receiverHost()
			if play && hostErr != nil {
				return hostErr
			}
			ln, err := net.Listen("tcp", listen)
			if err != nil {
				return &rn301.Error{Kind: rn301.KindUsage, Msg: "cannot listen on " + listen + ": " + err.Error()}
			}
			srv, stop := serveRelay(cmd.Context(), relay.Handler(src, a.stderr))
			served := make(chan error, 1)
			go func() { served <- srv.Serve(ln) }()
			defer stop()

			out := struct {
				Relaying string             `json:"relaying"`
				URL      string             `json:"url"`
				State    *rn301.StreamState `json:"state,omitempty"`
			}{Relaying: srcURL, URL: relayURL(ln.Addr().(*net.TCPAddr), host)}

			if play {
				err := a.with(func(ctx context.Context, c *rn301.Client, _ []string) error {
					st, err := c.PlayStream(ctx, out.URL, name)
					out.State = st
					return err
				})(cmd, argv)
				if err != nil {
					return err
				}
			}
			if err := a.printJSON(out); err != nil {
				return err
			}

			select {
			case <-cmd.Context().Done():
				return nil
			case err := <-served:
				if errors.Is(err, http.ErrServerClosed) {
					return nil
				}
				return &rn301.Error{Kind: rn301.KindNetwork, Msg: "relay stopped: " + err.Error()}
			}
		},
	}
	f := cmd.Flags()
	f.StringVar(&listen, "listen", ":8000", "address to serve the relay on")
	f.BoolVar(&play, "play", false, "also play the relay URL on the receiver")
	f.StringVar(&cookies, "cookies-from-browser", "", `browser whose YouTube cookies yt-dlp uses (`+strings.Join(relay.CookieBrowsers, ", ")+`); saved for later runs, "none" clears it`)
	f.StringVar(&title, "title", "", `title shown on the receiver with --play (default the station name, or "Stream")`)
	return cmd
}

// serveRelay returns a server for h whose requests are canceled when ctx is
// or stop is called. stop closes the server, cancels running requests and
// waits briefly for them to end: a relayed connection is hijacked, so
// closing the server alone neither ends it nor kills a yt-dlp/ffmpeg
// pipeline behind it (which runs in its own process group, out of reach of
// the terminal's Ctrl-C).
func serveRelay(ctx context.Context, h http.Handler) (srv *http.Server, stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	var mu sync.Mutex
	var active sync.WaitGroup
	stopped := false
	srv = &http.Server{
		BaseContext: func(net.Listener) context.Context { return ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			if stopped {
				mu.Unlock()
				http.Error(w, "relay stopping", http.StatusServiceUnavailable)
				return
			}
			active.Add(1)
			mu.Unlock()
			defer active.Done()
			h.ServeHTTP(w, r)
		}),
	}
	return srv, func() {
		srv.Close()
		mu.Lock()
		stopped = true
		mu.Unlock()
		cancel()
		done := make(chan struct{})
		go func() { active.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
}

// relaySource resolves a URL or saved station name to the source to serve,
// its URL and the default title. YouTube links are extracted and converted
// to MP3 (yt-dlp and ffmpeg must be on PATH); others are fetched over http.
func (a *app) relaySource(arg string) (src relay.Source, url, name string, err error) {
	url, name, err = a.relayURLArg(arg)
	if err != nil {
		return nil, "", "", err
	}
	if !relay.IsYouTube(url) {
		return relay.HTTPSource{URL: url, Client: relay.Client()}, url, name, nil
	}
	cfg, err := a.config()
	if err != nil {
		return nil, "", "", err
	}
	yt, err := relay.YouTubeSource(url, cfg.YouTubeCookiesBrowser, a.stderr)
	if err != nil {
		return nil, "", "", &rn301.Error{Kind: rn301.KindUsage, Msg: err.Error()}
	}
	if name == "Stream" {
		name = "YouTube"
	}
	return yt, url, name, nil
}

// saveCookiesBrowser saves --cookies-from-browser in the config file; "none"
// or "" clears it.
func (a *app) saveCookiesBrowser(v string) error {
	if v == "none" {
		v = ""
	}
	if v != "" {
		if err := relay.CheckCookiesBrowser(v); err != nil {
			return &rn301.Error{Kind: rn301.KindUsage, Msg: err.Error()}
		}
	}
	cfg, err := a.config()
	if err != nil {
		return err
	}
	if cfg.YouTubeCookiesBrowser == v {
		return nil
	}
	cfg.YouTubeCookiesBrowser = v
	return a.saveConfig()
}

// relayURLArg resolves a URL or saved station name to the URL and the
// default title.
func (a *app) relayURLArg(arg string) (url, name string, err error) {
	if strings.Contains(arg, "://") {
		l := strings.ToLower(arg)
		if !strings.HasPrefix(l, "http://") && !strings.HasPrefix(l, "https://") {
			return "", "", &rn301.Error{Kind: rn301.KindUsage, Msg: "stream URL must start with http:// or https://, got " + arg}
		}
		return arg, "Stream", nil
	}
	cfg, err := a.config()
	if err != nil {
		return "", "", err
	}
	i := cfg.Find(arg)
	if i < 0 {
		return "", "", unknownStation(cfg, arg)
	}
	return cfg.Stations[i].URL, cfg.Stations[i].Name, nil
}

// relayURL is the URL the receiver should fetch: the listen address if it is
// a specific IP, else this machine's address on the route to the receiver
// (or to anywhere, if the receiver's address is unknown).
func relayURL(addr *net.TCPAddr, receiver string) string {
	ip := ""
	if addr.IP != nil && !addr.IP.IsUnspecified() {
		ip = addr.IP.String()
	} else {
		if receiver == "" {
			receiver = "192.0.2.1" // TEST-NET: picks the default route; nothing is sent
		}
		if local, err := relay.LocalIP(receiver); err == nil {
			ip = local
		} else {
			ip = "127.0.0.1"
		}
	}
	return "http://" + net.JoinHostPort(ip, strconv.Itoa(addr.Port)) + relay.Path
}
