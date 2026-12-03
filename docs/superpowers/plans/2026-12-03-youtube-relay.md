# YouTube Relay Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `yamaha-np stream relay <youtube-url> --play` plays a YouTube video's audio on the R-N301, by extracting it with `yt-dlp`, converting it to MP3 with `ffmpeg`, and serving it through the existing relay.

**Architecture:** The relay handler stops taking a URL and takes a `relay.Source` instead: something that opens one audio body per receiver connection. The current behaviour becomes `HTTPSource`. A new `PipeSource` runs a chain of external commands (`yt-dlp … | ffmpeg …`) and serves the last command's output. `stream relay` picks `YouTubeSource` when the URL's host is YouTube, and `HTTPSource` otherwise. No new subcommand: `--listen`, `--play` and `--title` work unchanged.

**Tech Stack:** Go 1.26, cobra, `os/exec`; `yt-dlp` and `ffmpeg` as runtime tools on PATH.

**Spec:** No spec file. The design was agreed in conversation on 2026-12-03: use yt-dlp + ffmpeg, keep the HTTP/1.0 relay, resolve the video again on every connection, and rely on TCP backpressure for pacing (no `-re`).

## Global Constraints

- No new Go module dependencies (go.mod stays `cobra` only). yt-dlp and ffmpeg are runtime tools found on PATH, never vendored.
- The receiver plays MP3, WMA and LPCM only, so YouTube output is always MP3 announced as `audio/mpeg`.
- The relay answers `HTTP/1.0 200 OK` with no `Content-Length` and no `Transfer-Encoding` (existing behaviour, keep it).
- Errors go out as `*rn301.Error`. A problem with the user's setup or input (bad URL, missing tool) is `rn301.KindUsage` (exit 2).
- Tests are hermetic: no network, no real yt-dlp or ffmpeg. Fake tools are shell scripts in `t.TempDir()`, put on PATH with `t.Setenv("PATH", …)`.
- Fixed ffmpeg arguments (MP3, 44.1 kHz stereo, 192 kbit/s):
  `ffmpeg -hide_banner -loglevel error -i pipe:0 -vn -ac 2 -ar 44100 -c:a libmp3lame -b:a 192k -f mp3 pipe:1`
- Fixed yt-dlp arguments:
  `yt-dlp --no-progress --retries 2 --fragment-retries 2 --socket-timeout 10 --no-playlist --playlist-items 1 -f bestaudio/best -o - -- <url>` (changed after final review; was `--quiet --no-warnings`), and `PipeSource.FirstByteTimeout` 30s for YouTube

## Review Focus

1. **Unavailable, private or region-blocked video:** yt-dlp exits non-zero before writing any audio. The receiver must get a `502`, and yt-dlp's error must appear in the log. It must not get `200` with an empty body. Tested in Task 2 (`TestPipeSourceFailsBeforeOutput`) and Task 3.
2. **Receiver stops or disconnects mid-track:** both child processes are killed and reaped promptly, with no orphaned `yt-dlp` or `ffmpeg` left behind. Tested in Task 2 (`TestPipeSourceCloseKills`).
3. **Receiver reconnects or retries:** every connection starts a fresh pipeline and gets the full audio. Tested in Task 3 (`TestYouTubeSourceThroughHandler` does two GETs).
4. **Playlist URLs (`watch?v=X&list=Y`, `playlist?list=Y`):** exactly one video plays, not a concatenated playlist. Pinned by the argument assertion in Task 3 (`--no-playlist --playlist-items 1`).
5. **yt-dlp or ffmpeg not installed:** a usage error that names the missing tool, reported before listening or sending anything to the receiver. Tested in Task 4 (`TestStreamRelayYouTubeMissingTool`).

---

### Task 1: `relay.Source` and `HTTPSource`

Refactor only. Behaviour stays identical, and the existing relay tests keep passing after their call sites are updated.

**Files:**
- Modify: `internal/relay/relay.go` (`Handler`, and the upstream fetch moves into `HTTPSource.Open`)
- Modify: `internal/relay/relay_test.go` (call sites)
- Modify: `internal/cli/relay.go:62` (call site)

**Interfaces:**
- Produces:
  ```go
  // Source opens the audio for one receiver connection.
  type Source interface {
      // Open starts the audio. contentType is what the relay announces.
      // The caller closes body.
      Open(ctx context.Context) (body io.ReadCloser, contentType string, err error)
  }
  type HTTPSource struct {
      URL    string
      Client *http.Client
  }
  func (s HTTPSource) Open(ctx context.Context) (io.ReadCloser, string, error)
  func Handler(src Source, log io.Writer) http.Handler
  ```

- [ ] **Step 1: Update tests to the new signature.** Replace `Handler(x, c, &log)` with `Handler(HTTPSource{URL: x, Client: c}, &log)` in `relay_test.go`. Add `TestHandlerSourceError`: a `Source` stub whose `Open` returns `errors.New("boom")` must produce a response starting `HTTP/1.1 502`, and the log must contain `boom`.
- [ ] **Step 2: Run `go test ./internal/relay/`.** Expected: build failure (undefined `HTTPSource`).
- [ ] **Step 3: Implement.** `HTTPSource.Open` holds the current request, User-Agent, status check and `ContentType` logic, and returns errors such as `upstream answered 404 Not Found`. `Handler` calls `src.Open(r.Context())` and turns an error into a logged 502. It keeps the AAC warning (now based on the returned content type), the hijack, the HTTP/1.0 header and the HEAD early return. Update `internal/cli/relay.go` to `relay.Handler(relay.HTTPSource{URL: src, Client: relay.Client()}, a.stderr)`.
- [ ] **Step 4: Run `go test ./...`.** Expected: PASS, including the existing `TestStreamRelay*`.
- [ ] **Step 5: Commit** `refactor(relay): serve from a Source interface`.

### Task 2: `PipeSource`: serve the output of a command pipeline

**Files:**
- Create: `internal/relay/pipe.go`
- Create: `internal/relay/pipe_test.go`

**Interfaces:**
- Consumes: `Source` (Task 1).
- Produces:
  ```go
  // PipeSource runs Cmds as a pipeline (each one's stdout feeds the next one's
  // stdin) and serves the last command's stdout as ContentType.
  type PipeSource struct {
      Cmds        [][]string // argv per command; at least one
      ContentType string
      Log         io.Writer  // each command's stderr, line by line, prefixed "<argv[0]>: "
  }
  func (p PipeSource) Open(ctx context.Context) (io.ReadCloser, string, error)
  ```

Behaviour that the signature doesn't settle:
- Start the commands with `exec.CommandContext`, and connect them with `cmd.StdoutPipe()` → next `cmd.Stdin`.
- **Wait for the first byte before returning.** Wrap the last stdout in a `bufio.Reader` and `Peek(1)`. If that fails (EOF or error), kill and wait for every command, then return an error built from the first command that exited non-zero: `"<argv[0]>: <exit error>: <last stderr line>"`. This is what turns an unavailable video into a 502 (Review Focus 1). Keep the last stderr line of each command in a small buffer, as well as forwarding it to `Log`.
- The returned `Close` kills every process that's still running (`Process.Kill`), waits for all of them, and is safe to call twice. The handler's existing `defer Close` then cleans up when the receiver disconnects (Review Focus 2).
- If a command fails to start (binary missing), kill and wait for the ones already started, and return the start error.

- [ ] **Step 1: Write the failing tests** in `pipe_test.go`. They need only `sh`, `tr`, `cat` and `yes`.
  - `TestPipeSourceChains`: `Cmds: {{"sh","-c","printf hello"},{"tr","a-z","A-Z"}}`, `ContentType: "audio/mpeg"`. Reading the whole body gives `"HELLO"` and the content type is `"audio/mpeg"`. `Close()` returns nil.
  - `TestPipeSourceFailsBeforeOutput`: `Cmds: {{"sh","-c","echo 'ERROR: Video unavailable' >&2; exit 1"},{"cat"}}`. `Open` returns a non-nil error that contains `"Video unavailable"`. The log also contains `"sh: ERROR: Video unavailable"`.
  - `TestPipeSourceCloseKills`: `Cmds: {{"yes"},{"cat"}}`. Read 1 KiB, then call `Close()`, which must return within 2 s (run it in a goroutine and fail on timeout). A second `Close()` must not panic.
  - `TestPipeSourceMissingBinary`: `Cmds: {{"sh","-c","yes"},{"no-such-tool-xyz"}}`. `Open` returns an error containing `"no-such-tool-xyz"`, and doesn't hang.
- [ ] **Step 2: Run `go test ./internal/relay/ -run PipeSource`.** Expected: build failure (undefined `PipeSource`).
- [ ] **Step 3: Implement `PipeSource`** in `pipe.go` as described above.
- [ ] **Step 4: Run `go test -race ./internal/relay/`.** Expected: PASS with no race reports.
- [ ] **Step 5: Commit** `feat(relay): PipeSource serves a command pipeline's output`.

### Task 3: YouTube detection and `YouTubeSource`

**Files:**
- Create: `internal/relay/youtube.go`
- Create: `internal/relay/youtube_test.go`

**Interfaces:**
- Consumes: `PipeSource`, `Handler` (Tasks 1–2).
- Produces:
  ```go
  // IsYouTube reports whether u is an http(s) URL on youtube.com (any
  // subdomain, e.g. www., m., music.) or youtu.be.
  func IsYouTube(u string) bool
  // YouTubeSource is a PipeSource that extracts u's audio with yt-dlp and
  // converts it to MP3 with ffmpeg. It fails if either tool is not on PATH.
  func YouTubeSource(u string, log io.Writer) (PipeSource, error)
  ```
- The missing-tool error is a plain `error` with exactly this text: `yt-dlp not found on PATH (install it, e.g. "brew install yt-dlp")`, or the same with `ffmpeg`. Task 4 wraps it as a usage error.

- [ ] **Step 1: Write the failing tests.**
  - `TestIsYouTube` (table). True: `https://www.youtube.com/watch?v=abc`, `https://youtube.com/watch?v=abc`, `https://m.youtube.com/watch?v=abc`, `https://music.youtube.com/watch?v=abc`, `https://youtu.be/abc`, `http://youtu.be/abc`, `HTTPS://WWW.YOUTUBE.COM/watch?v=abc`. False: `https://example.com/live.mp3`, `https://notyoutube.com/x`, `https://youtube.com.evil.example/x`, `ftp://youtube.com/x`, `not a url`.
  - `TestYouTubeSourceArgs`: put fake `yt-dlp` and `ffmpeg` scripts (`#!/bin/sh`, `exit 0`) in a temp dir, `t.Setenv("PATH", dir)`. `YouTubeSource("https://youtu.be/abc", io.Discard)` returns `Cmds` whose first element ends with exactly `--quiet --no-warnings --no-playlist --playlist-items 1 -f bestaudio/best -o - -- https://youtu.be/abc`, and whose second element is exactly the ffmpeg argv from Global Constraints. `ContentType == "audio/mpeg"`. `argv[0]` may be the LookPath result.
  - `TestYouTubeSourceMissingTool`: PATH holds only `ffmpeg`, so the error equals the yt-dlp message above. PATH holds only `yt-dlp`, so it equals the ffmpeg message.
  - `TestYouTubeSourceThroughHandler`: fake `yt-dlp` prints `webm-bytes` to stdout. Fake `ffmpeg` is `#!/bin/sh` followed by `tr a-z A-Z`, standing in for conversion. Serve `Handler(src, &log)` through `httptest.NewServer` and `get` twice (the helper in `relay_test.go`). Both bodies are `WEBM-BYTES` and both headers contain `Content-Type: audio/mpeg` (Review Focus 3). Then make a fake `yt-dlp` that does `echo 'ERROR: Private video' >&2; exit 1`. The response starts `HTTP/1.1 502` and the log contains `Private video` (Review Focus 1).
- [ ] **Step 2: Run `go test ./internal/relay/ -run YouTube`.** Expected: build failure.
- [ ] **Step 3: Implement.** `IsYouTube` parses with `net/url`, requires scheme `http`/`https`, lowercases the host, and matches `youtube.com`, `*.youtube.com` and `youtu.be`. `YouTubeSource` calls `exec.LookPath` for each tool, yt-dlp first.
- [ ] **Step 4: Run `go test -race ./internal/relay/`.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(relay): YouTube source via yt-dlp and ffmpeg`.

### Task 4: `stream relay` plays YouTube URLs, plus docs

**Files:**
- Modify: `internal/cli/relay.go` (`relaySource`, `RunE`, `Long`, `Example`)
- Modify: `internal/cli/relay_test.go`
- Modify: `internal/cli/stream.go:138-143` (mention YouTube in the group help)
- Modify: `README.md:97` (command table row) and `README.md:125-131` (example)
- Modify: `docs/yamaha-rn301-api.md`, near line 238 (a short note that YouTube needs transcoding to MP3, and how the relay does it)

**Interfaces:**
- Consumes: `relay.Source`, `relay.HTTPSource`, `relay.Client()`, `relay.IsYouTube`, `relay.YouTubeSource` (Tasks 1–3).
- Changes: `func (a *app) relaySource(arg string) (src relay.Source, url, name string, err error)`. `url` is the resolved URL for the `"relaying"` output, and `name` is the default title. It resolves saved station names first, then checks `IsYouTube` on the resolved URL, so a saved station holding a YouTube URL works too. YouTube URLs get the default title `"YouTube"`. A `YouTubeSource` error becomes `&rn301.Error{Kind: rn301.KindUsage, Msg: err.Error()}`, and this happens before `net.Listen` and before `--play` does anything.

- [ ] **Step 1: Write the failing tests** in `internal/cli/relay_test.go`.
  - `TestStreamRelayYouTube`: fake `yt-dlp` (`printf mp3-from-yt`) and fake `ffmpeg` (`cat`) on PATH via `t.Setenv`. `startRelay(t, env, "https://www.youtube.com/watch?v=abc")` outputs `relaying == "https://www.youtube.com/watch?v=abc"`. `http.Get(url)` returns `Content-Type: audio/mpeg` with body `mp3-from-yt`.
  - `TestStreamRelayYouTubeMissingTool`: PATH holds only fake `ffmpeg`. Set up a fake receiver with `newRecv` and point `testClientOptions` at it, as `TestStreamRelayPlay` does. Then `runEnv(…, "stream","relay","https://youtu.be/abc","--play")` with `YAMAHA_HOST=127.0.0.1` exits with code 2, `errJSON` code is `"usage"`, the message contains `yt-dlp not found`, and `len(f.sent("u:SetAVTransportURI")) == 0` (Review Focus 5).
- [ ] **Step 2: Run `go test ./internal/cli/ -run StreamRelay`.** Expected: the new tests FAIL. The URL is relayed as HTTP, so the fake tools are never run.
- [ ] **Step 3: Implement** the `relaySource` change and wire `src` into `relay.Handler(src, a.stderr)`.
  - Add to `Long`: YouTube links (youtube.com, youtu.be) are extracted with yt-dlp and converted to MP3 with ffmpeg, so both tools must be installed. Each connection starts the video from the beginning, and there is no seeking.
  - Add an `Example` line: `yamaha-np stream relay 'https://www.youtube.com/watch?v=VIDEO' --play`.
  - Update the README row, README example, `stream.go` help text and API doc note to say the same.
- [ ] **Step 4: Run `go test -race ./... && go vet ./...`.** Expected: PASS.
- [ ] **Step 5: Manual check (needs `brew install yt-dlp`, the receiver on).** Run `go run ./cmd/yamaha-np stream relay 'https://www.youtube.com/watch?v=<some video>' --play`. Expected: JSON with `"state":{"state":"PLAYING",…}` and audio from the receiver. After Ctrl-C, `pgrep -fl 'yt-dlp|ffmpeg'` shows nothing.
- [ ] **Step 6: Commit** `feat(cli): stream relay plays YouTube links`.
