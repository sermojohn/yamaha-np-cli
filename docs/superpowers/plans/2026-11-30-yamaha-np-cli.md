# yamaha-np CLI Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A Go CLI `yamaha-np` that controls a Yamaha R-N301 by IP, one subcommand per API operation, JSON output, cobra help on every command, built on an importable client package.

**Architecture:** `pkg/rn301` is a typed client over two transports (YNC XML on port 80, UPnP AVTransport SOAP on 8080) and owns all timing quirks. `internal/cli` is a thin cobra layer: parse args → call client → print JSON / map errors to exit codes. `cmd/yamaha-np` just calls `cli.Execute()`.

**Tech Stack:** Go 1.26, `github.com/spf13/cobra`, stdlib `encoding/xml`, `net/http`, `net/http/httptest`.

**Spec:** [docs/superpowers/specs/2026-11-30-yamaha-np-cli-design.md](../specs/2026-11-30-yamaha-np-cli-design.md) — and the API reference it builds on, [docs/yamaha-rn301-api.md](../../yamaha-rn301-api.md). Executors read both.

## Global Constraints

- Module `github.com/sermojohn/yamaha-np-cli`; binary `yamaha-np`; Go 1.26.
- Only external dependency: `github.com/spf13/cobra`.
- YNC: `POST http://$HOST/YamahaRemoteControl/ctrl`, header `Content-Type: text/xml; charset="utf-8"`, body `<?xml version="1.0" encoding="utf-8"?><YAMAHA_AV cmd="PUT|GET">…</YAMAHA_AV>`.
- AVTransport: `POST http://$HOST:8080/AVTransport/ctrl`, `SOAPACTION: "urn:schemas-upnp-org:service:AVTransport:1#<Action>"`, envelope exactly as `yavt` in the API doc, `<InstanceID>0</InstanceID>` first.
- Every request body must match the API doc's XML byte-for-byte (tests assert this).
- stdout: compact JSON (`--pretty` indents). Set commands print `{"ok":true}` (plus readback where the spec says). Errors: stderr `{"error":"…","code":"<kind>","rc":n}` (`rc` omitted when 0, `upnp_code` added for UPnP).
- Exit codes: 0 ok, 1 receiver/protocol/timeout, 2 usage, 3 network.
- Global flags: `--host` (env `YAMAHA_HOST`, required), `--timeout` (default `5s`), `--no-wait`, `--pretty`.
- Commands marked [HA] / unverified in the API doc say so in their cobra `Long` text.
- No test talks to a real receiver.
- Every cobra command has non-empty `Short`, `Long`, `Example`.

## Review Focus

1. Wrong/unreachable IP → must exit 3 with a JSON `network` error within `--timeout`, never hang or print a Go stack. (Test in Task 8.)
2. Input names as people type them: `"net radio"`, `netradio`, `NET_RADIO`, `tuner`, `spotify`, `line2` → all normalize to the receiver's exact value; unknown → usage error listing valid values. (Test in Task 2.)
3. Receiver in standby (RC 4) for a non-power command → after the 2 s retry, exit 1 with `code:"standby"`; never `{"ok":true}`. (Test in Task 1 + Task 8.)
4. Metadata with non-ASCII or `&` (`PÃ¤ev`, `Rock &amp;amp; Roll`) → valid UTF-8 JSON with `Päev`, `Rock & Roll`. (Test in Task 4.)
5. Stream URL / title containing `&`, `<`, `"` (e.g. `?a=1&b=2`, `Tom & "Jerry"`) → correctly escaped in CurrentURI and twice-escaped inside the DIDL metadata. (Test in Task 6.)

---

## File Structure

```
go.mod / go.sum
cmd/yamaha-np/main.go             os.Exit(cli.Execute())
pkg/rn301/
  client.go     Client, options, Get/Put, RC + HTTP status handling, RC 4 retry, sleep hook
  errors.go     ErrorKind, *Error
  xmlutil.go    fixed-point Val/Exp parsing, bool mapping (On/Off, Assert/Negate)
  main_zone.go  Status, power, volume, mute, input (+ NormalizeInput, settle wait)
  tuner.go      TunerInfo, presets, preset select/next/prev, freq, step, seek, config
  playback.go   source tags, NowPlaying, playback actions, shuffle, repeat
  text.go       net-radio text repair
  menu.go       MenuPage, list/ready-poll/jump/select/open/back
  avt.go        SOAP client, faults, PlayStream/StopStream/StreamState
  system.go     SystemInfo, NetworkStandby, Raw
  fake_test.go  scripted httptest fake server shared by all package tests
  testdata/     captured replies (copied from capture folder) + derived fixtures
internal/cli/
  root.go output.go main_zone.go tuner.go playback.go menu.go stream.go system.go
  cli_test.go   run() helper + per-command tests + help-completeness test
README.md
```

---

### Task 1: Module, transport client and errors

**Files:**
- Create: `go.mod`, `pkg/rn301/client.go`, `pkg/rn301/errors.go`, `pkg/rn301/fake_test.go`, `pkg/rn301/client_test.go`
- Create: `pkg/rn301/testdata/*.xml` — copy all files from `/private/tmp/claude-502/-Users-ioannis-code-yamaha-np-cli/62f27088-c63c-4e4d-a5b5-6450a48f5256/scratchpad/captures/` except `desc.xml`. If that folder is gone, recreate the fixtures from the "Captured reply shapes" section of the spec (it lists every element).

**Interfaces:**
- Produces:
  ```go
  type ErrorKind string
  const (KindStandby="standby"; KindInvalidValue="invalid_value"; KindUnsupported="unsupported_on_input";
         KindUPnP="upnp"; KindTimeout="timeout"; KindNetwork="network"; KindUsage="usage"; KindProtocol="protocol")
  type Error struct{ Kind ErrorKind; RC int; UPnPCode int; Msg string }   // Error() string
  type Option func(*Client)
  func New(host string, opts ...Option) *Client
  func WithTimeout(d time.Duration) Option
  func WithNoWait() Option
  func WithEndpoints(yncURL, avtURL string) Option            // tests / non-default ports
  func WithSleep(f func(ctx context.Context, d time.Duration) error) Option  // tests: fake clock
  func (c *Client) Get(ctx context.Context, fragment string) ([]byte, error)
  func (c *Client) Put(ctx context.Context, fragment string) ([]byte, error)
  func (c *Client) sleep(ctx context.Context, d time.Duration) error   // no-op returning nil when NoWait
  ```
  Fake server (test-only, same package): `newFake(t) *fake` with `f.on(substring, status int, body string)` matched against request body in registration order (a rule may be registered with a count to return different replies in sequence: `f.seq(substring, replies ...reply)`), `f.requests() []string`, `f.client(opts...) *Client` pre-wired with `WithEndpoints` and an instant `WithSleep` that records durations in `f.slept`.

- [ ] **Step 1: Init module** — `go mod init github.com/sermojohn/yamaha-np-cli`, copy fixtures into `pkg/rn301/testdata/`.
- [ ] **Step 2: Write failing tests** in `client_test.go`:
  - `TestGetSendsExactEnvelope`: `c.Get(ctx, "<Main_Zone><Volume><Lvl>GetParam</Lvl></Volume></Main_Zone>")` → fake saw body `<?xml version="1.0" encoding="utf-8"?><YAMAHA_AV cmd="GET"><Main_Zone><Volume><Lvl>GetParam</Lvl></Volume></Main_Zone></YAMAHA_AV>`, header `Content-Type: text/xml; charset="utf-8"`, method POST; returns the `volume.xml` bytes.
  - `TestRCErrors`: reply `RC="3"` → `*Error{Kind:KindInvalidValue, RC:3}`; `RC="4"` repeated → `KindStandby`, RC 4, after sleeps totalling 2 s in 250 ms steps; `RC="4"` then `RC="0"` → success after one sleep; unknown RC 5 → `KindProtocol`, RC 5.
  - `TestRC4NoRetryWithNoWait`: `WithNoWait()` → `KindStandby` after exactly one request.
  - `TestHTTP400`: status 400 empty body → `KindUnsupported`.
  - `TestNetworkError`: client pointed at a closed listener → `KindNetwork`; a server that sleeps past `WithTimeout(50ms)` → `KindNetwork` with "timeout" in Msg.
- [ ] **Step 3: Run** `go test ./pkg/rn301/ -run 'TestGet|TestRC|TestHTTP|TestNetwork'` — expect FAIL (undefined).
- [ ] **Step 4: Implement** `client.go`/`errors.go`. Parse `RC` attribute from the root element with `encoding/xml` (decode only the root start element). Default endpoints `http://<host>/YamahaRemoteControl/ctrl` and `http://<host>:8080/AVTransport/ctrl`. Default sleep: `select` on `time.After` / `ctx.Done()`.
- [ ] **Step 5: Run** the same command — PASS. Also `go vet ./...`.
- [ ] **Step 6: Commit** — `git add go.mod pkg/rn301 && git commit -m "feat(rn301): YNC transport client with RC handling"`

### Task 2: Main zone — status, power, volume, mute, input

**Files:** Create `pkg/rn301/xmlutil.go`, `pkg/rn301/main_zone.go`, `pkg/rn301/main_zone_test.go`

**Interfaces:**
- Consumes: Task 1 `Get`, `Put`, `sleep`, `*Error`.
- Produces:
  ```go
  type Status struct{ Power string `json:"power"`; Volume int `json:"volume"`; Mute bool `json:"mute"`; Input string `json:"input"` }
  func (c *Client) Status(ctx) (*Status, error)
  func (c *Client) PowerOn(ctx) error          // reads Status; if Standby → PUT On, sleep 6s; if On → no PUT
  func (c *Client) Standby(ctx) error
  func (c *Client) Volume(ctx) (int, error)
  func (c *Client) SetVolume(ctx, v int) error  // 0..100 else *Error{Kind:KindUsage}, no request sent
  func (c *Client) StepVolume(ctx, delta int) (int, error)  // read, clamp 0..100, set, return new
  func (c *Client) Mute(ctx) (bool, error)      // from Basic_Status
  func (c *Client) SetMute(ctx, on bool) error
  func (c *Client) Input(ctx) (string, error)
  func (c *Client) SetInput(ctx, input string) error  // NormalizeInput; if already selected → no PUT, no wait;
                                                      // else PUT then sleep 1s (TUNER) / 3s (SERVER) / 0
  func (c *Client) EnsureInput(ctx, input string, switchIfNeeded bool) error
                                                      // ≠ current: switch → SetInput, else KindUnsupported "input is X, need Y (use --switch)"
  func NormalizeInput(s string) (string, error)       // case-insensitive; spaces/underscores ignored
  var Inputs = []string{"TUNER","NET RADIO","Spotify","SERVER","AirPlay","CD","OPTICAL","COAXIAL","LINE1","LINE2","LINE3"}
  // xmlutil.go
  func fixedPoint(val, exp int) float64; func onOff(s string) bool; func assertNegate(s string) bool
  ```
- [ ] **Step 1: Write failing tests:**
  - `TestStatus` with `basic_status.xml` → `Status{Power:"On", Volume:25, Mute:false, Input:"SERVER"}`.
  - `TestPowerOnFromStandby`: Basic_Status reply with `<Power>Standby</Power>` → PUT body `<System><Power_Control><Power>On</Power></Power_Control></System>` sent, `f.slept == [6s]`. `TestPowerOnAlreadyOn` → no PUT, no sleep.
  - `TestSetVolume`: 25 → body contains `<Main_Zone><Volume><Lvl><Val>25</Val><Exp>0</Exp><Unit></Unit></Lvl></Volume></Main_Zone>`; 101 and -1 → `KindUsage`, zero requests.
  - `TestStepVolume`: current 25, +3 → sets 28 returns 28; current 99, +5 → sets 100.
  - `TestSetMute`: on → `<Main_Zone><Volume><Mute>On</Mute></Volume></Main_Zone>`.
  - `TestNormalizeInput` table: `"net radio"`,`"netradio"`,`"NET_RADIO"`→`"NET RADIO"`; `"tuner"`→`"TUNER"`; `"spotify"`→`"Spotify"`; `"airplay"`→`"AirPlay"`; `"line2"`→`"LINE2"`; `"usb"` → `KindUsage` whose Msg lists all `Inputs`.
  - `TestSetInputSettle`: current SERVER, set tuner → PUT `<Main_Zone><Input><Input_Sel>TUNER</Input_Sel></Input></Main_Zone>`, slept `[1s]`; to SERVER from TUNER → `[3s]`; to Spotify → no sleep; to current input → no PUT.
  - `TestEnsureInput`: current SERVER, need TUNER, switch=false → `KindUnsupported`; switch=true → SetInput called.
- [ ] **Step 2: Run** `go test ./pkg/rn301/ -run 'TestStatus|TestPower|TestSetVolume|TestStepVolume|TestSetMute|TestNormalizeInput|TestSetInput|TestEnsureInput'` — FAIL.
- [ ] **Step 3: Implement.** Unmarshal into small structs mirroring the captured XML.
- [ ] **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** — `feat(rn301): main zone status, power, volume, mute, input`

### Task 3: Tuner

**Files:** Create `pkg/rn301/tuner.go`, `pkg/rn301/tuner_test.go`, derived fixtures `testdata/tuner_play_info_tuning.xml` (Search_Mode `Tuning`, Current Val `10285`) and `testdata/tuner_play_info_seeking.xml` (Current Val `Auto Up`, no Exp/Unit).

**Interfaces:**
- Consumes: Task 2 `EnsureInput`, `fixedPoint`, `assertNegate`.
- Produces:
  ```go
  type TunerInfo struct{ Ready bool `json:"ready"`; SearchMode string `json:"search_mode"`; Preset int `json:"preset,omitempty"`;
    Band string `json:"band"`; Freq float64 `json:"freq"`; Unit string `json:"unit"`; Tuned bool `json:"tuned"`; Stereo bool `json:"stereo"`;
    ProgramService string `json:"program_service,omitempty"`; ProgramType string `json:"program_type,omitempty"`;
    RadioText string `json:"radio_text,omitempty"` }     // RadioText = A + " " + B trimmed
  type Preset struct{ Preset int `json:"preset"`; Band string `json:"band"`; Freq float64 `json:"freq"`; Unit string `json:"unit"` }
  type TunerConfig struct{ FMMin, FMMax, FMStep float64 /* json fm_min… */; AMMin, AMMax, AMStep float64; RDS bool }
  func (c *Client) TunerInfo(ctx) (*TunerInfo, error)
  func (c *Client) TunerPresets(ctx) ([]Preset, error)
  func (c *Client) SelectPreset(ctx, n int) error           // 1..39 else KindUsage
  func (c *Client) StepPreset(ctx, dir int) (int, error)    // +1/-1 over TunerPresets order, wraps; returns selected
  func (c *Client) TuneFM(ctx, mhz float64) error           // snap to nearest 0.05; outside 87.50..108.00 → KindUsage
  func (c *Client) StepFM(ctx, up bool) (*TunerInfo, error) // Val "Up"/"Down"
  func (c *Client) SeekFM(ctx, up bool) (*TunerInfo, error) // Val "Auto Up"/"Auto Down", poll TunerInfo every 250ms ≤10s
  func (c *Client) TunerConfig(ctx) (*TunerConfig, error)
  ```
  Tuner methods that change state do **not** call EnsureInput themselves; the CLI does (keeps the library composable). Document this on the methods.
- [ ] **Step 1: Write failing tests:**
  - `TestTunerInfo` (`tuner_play_info.xml`) → `{Ready:false, SearchMode:"Preset", Preset:22, Band:"FM", Freq:102.8, Unit:"MHz", Tuned:false, Stereo:false}`.
  - `TestTunerPresets` (`tuner_presets.xml`) → 39 entries; `[0]=={1,"FM",87.9,"MHz"}`, `[21]=={22,"FM",102.8,"MHz"}`; the `No Preset` item is absent.
  - `TestSelectPreset`: 22 → body `<Tuner><Play_Control><Preset><Preset_Sel>22</Preset_Sel></Preset></Play_Control></Tuner>`; 0, 40 → KindUsage.
  - `TestStepPreset`: current 22, +1 → selects 23; current 39, +1 → 1; current 1, -1 → 39.
  - `TestTuneFM`: 102.5 → `<Tuner><Play_Control><Tuning><Freq><FM><Val>10250</Val><Exp>2</Exp><Unit>MHz</Unit></FM></Freq></Tuning></Play_Control></Tuner>`; 102.52 → Val 10250; 102.53 → 10255; 87.4 and 108.1 → KindUsage.
  - `TestSeekFM`: seq replies seeking, seeking, tuning → returns Freq 102.85, two 250ms sleeps; PUT Val `Auto Up`. Always-seeking → `KindTimeout` after 10s of sleeps.
  - `TestStepFMDown` body Val `Down`.
- [ ] **Step 2: Run** `go test ./pkg/rn301/ -run Tun|Preset|Seek|StepFM` — FAIL.
- [ ] **Step 3: Implement.** `Freq` from `Current` when numeric; parse preset titles with `^(\d+) : (FM|AM) ([\d.]+) (MHz|kHz)$`.
- [ ] **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** — `feat(rn301): tuner info, presets, tuning and seek`

### Task 4: Playback, now playing, text repair

**Files:** Create `pkg/rn301/playback.go`, `pkg/rn301/text.go`, tests `playback_test.go`, `text_test.go`.

**Interfaces:**
- Consumes: Task 2 `Input`.
- Produces:
  ```go
  func SourceTag(input string) (string, bool)   // TUNER→Tuner, NET RADIO→NET_RADIO, Spotify, SERVER, AirPlay; others false
  func NormalizeSource(s string) (string, error) // accepts input names or tags ("netradio","server"…) → tag
  type NowPlaying struct{ Source string `json:"source"`; Ready bool `json:"ready"`; Playback string `json:"playback,omitempty"`;
    Station, Artist, Album, Song string /* json omitempty, snake_case */; PlayTime *int `json:"play_time,omitempty"`;
    Shuffle *bool `json:"shuffle,omitempty"`; Repeat string `json:"repeat,omitempty"`; Tuner *TunerInfo `json:"tuner,omitempty"` }
  func (c *Client) NowPlaying(ctx, source string) (*NowPlaying, error)  // source "" → current input; Tuner → fills .Tuner
  type PlaybackAction string  // "Play","Pause","Stop","Skip Fwd","Skip Rev"
  func (c *Client) Playback(ctx, source string, a PlaybackAction) error // source "" → current input; Tuner/no tag → KindUnsupported
  func (c *Client) SetShuffle(ctx, on bool) error       // SERVER
  func (c *Client) SetRepeat(ctx, mode string) error    // Off|One|All (case-insensitive) else KindUsage
  func repairText(s string) string                      // used for NET_RADIO fields
  ```
- [ ] **Step 1: Write failing tests:**
  - `TestNowPlayingServer` (`server_play_info.xml`) → `{Source:"SERVER", Ready:true, Playback:"Play", Song:"THE EAGLES - HOTEL CALIFORNIA (ADALT)", PlayTime:731, Shuffle:false, Repeat:"Off"}`; JSON omits artist/album/station.
  - `TestNowPlayingSpotify` → `Track` mapped to `Song`; `TestNowPlayingCurrentInput` with current SERVER issues the SERVER Play_Info GET.
  - `TestPlayback`: (NET_RADIO, Play) → `<NET_RADIO><Play_Control><Playback>Play</Playback></Play_Control></NET_RADIO>`; (Spotify, "Skip Fwd") body contains `Skip Fwd`; source Tuner → KindUnsupported, no PUT.
  - `TestShuffleRepeat`: `<SERVER><Play_Control><Play_Mode><Shuffle>On</Shuffle></Play_Mode></Play_Control></SERVER>`, repeat `all` → `<Repeat>All</Repeat>`, repeat `x` → KindUsage.
  - `TestRepairText` table: `"PÃ¤ev"`→`"Päev"`, `"Rock &amp; Roll"`→`"Rock & Roll"`, `"Plain"`→`"Plain"`, `"Päev"` (already correct) → unchanged.
- [ ] **Step 2: Run** `go test ./pkg/rn301/ -run 'NowPlaying|Playback|Shuffle|Repair'` — FAIL.
- [ ] **Step 3: Implement.** `repairText`: if every rune ≤ 0xFF and the bytes formed from those runes are valid UTF-8 containing a multi-byte sequence, return the re-decoded string; then replace `&amp;` with `&`.
- [ ] **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** — `feat(rn301): playback, now playing, shuffle/repeat`

### Task 5: Menus

**Files:** Create `pkg/rn301/menu.go`, `menu_test.go`; derived fixtures `testdata/netradio_list_busy.xml`, `testdata/netradio_list_page2.xml` (Menu_Layer 2, Current_Line 9, Max_Line 12, lines 1–4 Container/Item with text, 5–8 empty Unselectable).

**Interfaces:**
- Consumes: Task 4 `NormalizeSource`, `repairText`; Task 2 `Input`, `SourceTag`.
- Produces:
  ```go
  type MenuLine struct{ Index int `json:"index"`; Line int `json:"line"`; Text string `json:"text"`; Attribute string `json:"attribute"` }
  type MenuPage struct{ Source string `json:"source"`; Status string `json:"status"`; Layer int `json:"layer"`; Name string `json:"name"`;
    CurrentLine int `json:"current_line"`; MaxLine int `json:"max_line"`; Lines []MenuLine `json:"lines"` }
  func (c *Client) MenuSource(ctx, source string) (string, error) // "" → current input must be NET RADIO/SERVER else KindUnsupported; validates tag ∈ {NET_RADIO, SERVER}
  func (c *Client) MenuList(ctx, source string) (*MenuPage, error)       // one GET, no wait
  func (c *Client) MenuWaitReady(ctx, source string) (*MenuPage, error)  // poll 250ms ≤15s until Status=="Ready", else KindTimeout
  func (c *Client) MenuJump(ctx, source string, n int) (*MenuPage, error)   // wait ready; n<1 or n>MaxLine → KindUsage; PUT Jump_Line; wait ready;
                                                                            // if page start unchanged after 2s, resend once
  func (c *Client) MenuSelect(ctx, source string, n int) (*MenuPage, error) // MenuJump then Direct_Sel Line_((n-1)%8+1), wait ready
  func (c *Client) MenuOpen(ctx, source string, line int) (*MenuPage, error) // 1..8; Direct_Sel; wait ready
  func (c *Client) MenuBack(ctx, source string) (*MenuPage, error)          // Cursor Return; wait ready
  ```
  `Index` = absolute index = page start + line − 1, page start = `((CurrentLine-1)/8)*8+1`. Lines with empty text and `Unselectable` are omitted. With NoWait, the "wait ready" steps become a single MenuList.
- [ ] **Step 1: Write failing tests:**
  - `TestMenuList` (`netradio_list_info.xml`) → `{Source:"NET_RADIO", Status:"Ready", Layer:1, CurrentLine:1, MaxLine:0, Lines:[]}` (JSON `"lines":[]`, not null).
  - `TestMenuListPage2` → first line `{Index:9, Line:1, …}`; four lines.
  - `TestMenuWaitReady`: busy, busy, ready → two sleeps; always busy → KindTimeout.
  - `TestMenuSelect`: n=11 on page2 fixture (MaxLine 12) → bodies `<NET_RADIO><List_Control><Jump_Line>11</Jump_Line></List_Control></NET_RADIO>` then `<NET_RADIO><List_Control><Direct_Sel>Line_3</Direct_Sel></List_Control></NET_RADIO>`; n=13 and n=0 → KindUsage, no PUT.
  - `TestMenuBack` → `<NET_RADIO><List_Control><Cursor>Return</Cursor></List_Control></NET_RADIO>`.
  - `TestMenuSourceDefault`: current Spotify, source "" → KindUnsupported; current SERVER → "SERVER".
- [ ] **Step 2: Run** `go test ./pkg/rn301/ -run Menu` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** — `feat(rn301): menu browsing for net radio and server`

### Task 6: Stream playback (AVTransport)

**Files:** Create `pkg/rn301/avt.go`, `avt_test.go`. Fixtures: `avt_transport_info.xml`, `avt_media_info.xml`, `avt_fault.xml` (HTTP 500).

**Interfaces:**
- Consumes: Task 2 `PowerOn`, `SetInput` (its 3 s SERVER settle replaces `yplay`'s `sleep 3`).
- Produces:
  ```go
  func (c *Client) avt(ctx, action, argsXML string) ([]byte, error)  // fault → *Error{Kind:KindUPnP, UPnPCode, Msg:errorDescription}
  type StreamState struct{ State string `json:"state"`; Status string `json:"status"`; URI string `json:"uri,omitempty"`; Title string `json:"title,omitempty"` }
  func (c *Client) StreamState(ctx) (*StreamState, error)   // GetTransportInfo + GetMediaInfo (title from DIDL dc:title)
  func (c *Client) PlayStream(ctx, url, title string) (*StreamState, error)
       // https:// → KindUsage "receiver cannot play https; use the http:// URL"; title "" → "Stream";
       // PowerOn → SetInput("SERVER") → SetAVTransportURI → Play(<Speed>1</Speed>) → poll every 1s ≤15s for PLAYING else KindTimeout (Msg has last state)
  func (c *Client) StopStream(ctx) error
  ```
- [ ] **Step 1: Write failing tests:**
  - `TestStreamState` → `{State:"PLAYING", Status:"OK", URI:"http://radiostreaming.ert.gr/ert-zeppelin", Title:"Zeppelin"}`; SOAPACTION header `"urn:schemas-upnp-org:service:AVTransport:1#GetTransportInfo"`.
  - `TestAVTFault` → `*Error{Kind:KindUPnP, UPnPCode:718, Msg:"Invalid InstanceID"}`.
  - `TestPlayStreamHTTPS` → KindUsage, zero requests.
  - `TestPlayStreamEscaping` (Review Focus 5): url `http://x/s?a=1&b=2`, title `Tom & "Jerry"` → SetAVTransportURI body contains `<CurrentURI>http://x/s?a=1&amp;b=2</CurrentURI>`, and CurrentURIMetaData contains `&lt;dc:title&gt;Tom &amp;amp; &amp;quot;Jerry&amp;quot;&lt;/dc:title&gt;` and `protocolInfo=&quot;http-get:*:audio/mpeg:DLNA.ORG_PN=MP3&quot;`.
  - `TestPlayStreamFlow`: receiver in standby, input TUNER → request order: Basic_Status GET, Power On PUT, Input GET, Input_Sel SERVER PUT, SetAVTransportURI, Play, GetTransportInfo (TRANSITIONING) , GetTransportInfo (PLAYING), GetMediaInfo; slept includes 6s, 3s, 1s, 1s.
- [ ] **Step 2: Run** `go test ./pkg/rn301/ -run 'Stream|AVT'` — FAIL.
- [ ] **Step 3: Implement.** Build DIDL as in the API doc's `yplay`, escape with `xml.EscapeText` semantics (`&`,`<`,`>`,`"`), then escape the whole DIDL again for CurrentURIMetaData.
- [ ] **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** — `feat(rn301): stream playback via UPnP AVTransport`

### Task 7: System info, network standby, raw

**Files:** Create `pkg/rn301/system.go`, `system_test.go`.

**Interfaces:**
- Produces:
  ```go
  type SystemInfo struct{ Model string `json:"model"`; SystemID string `json:"system_id"`; Version string `json:"version"`; Features map[string]bool `json:"features"` }
  func (c *Client) SystemInfo(ctx) (*SystemInfo, error)
  func (c *Client) NetworkStandby(ctx) (bool, error)
  type RawResult struct{ RC int `json:"rc"`; Body string `json:"body"` }
  func (c *Client) Raw(ctx, cmd, fragment string) (*RawResult, error)   // cmd GET|PUT (case-insensitive); RC≠0 is returned in the result, not as error; HTTP/network errors are errors
  ```
- [ ] **Step 1: Write failing tests:** `TestSystemInfo` → `{Model:"R-N301", SystemID:"0E68C693", Version:"1.13/0.05", Features:{Main_Zone:true, Tuner:true, Spotify:true, Pandora:false, SERVER:true, NET_RADIO:true, AirPlay:true}}`; `TestNetworkStandby` → true; `TestRaw` GET returns `{RC:0, Body:<volume.xml>}`, reply RC 3 → `{RC:3,…}` with nil error, cmd `"POST"` → KindUsage.
- [ ] **Step 2: Run** `go test ./pkg/rn301/ -run 'System|NetworkStandby|Raw'` — FAIL.
- [ ] **Step 3: Implement.** Raw must bypass the RC→error mapping and RC 4 retry in `Get/Put` (share an internal `do(ctx, cmd, fragment) (rc int, body []byte, err error)`).
- [ ] **Step 4: Run** `go test ./pkg/rn301/` — all PASS.
- [ ] **Step 5: Commit** — `feat(rn301): system info, network standby, raw access`

### Task 8: CLI root, output, main-zone commands

**Files:** Create `cmd/yamaha-np/main.go`, `internal/cli/root.go`, `internal/cli/output.go`, `internal/cli/main_zone.go`, `internal/cli/cli_test.go`. `go get github.com/spf13/cobra`.

**Interfaces:**
- Consumes: Tasks 1–2.
- Produces:
  ```go
  func Execute() int                                   // runs os.Args, returns exit code
  func run(args []string, stdout, stderr io.Writer, getenv func(string) string) int  // testable core
  var testClientOptions []rn301.Option                 // tests inject WithEndpoints + instant sleep
  func clientFrom(cmd *cobra.Command) (*rn301.Client, error)  // host from flag, else YAMAHA_HOST, else usage error
  func printJSON(cmd *cobra.Command, v any) error      // honors --pretty
  func exitCode(err error) int                         // KindUsage→2, KindNetwork→3, other *rn301.Error→1, cobra arg/flag errors→2
  func writeError(w io.Writer, err error, pretty bool)
  ```
  Cobra: `SilenceErrors`, `SilenceUsage` on root; arg validation errors become usage errors (JSON on stderr, exit 2). `--help` prints cobra's text help to stdout, exit 0. Root `Long` explains `--host`/`YAMAHA_HOST`, JSON output and exit codes.
  Commands: `status`; `power on|standby|get`; `volume get|set <0-100>|up|down` (`--step`, default 1); `mute on|off|get`; `input get|set <INPUT>` (`set`'s Long lists `rn301.Inputs`; value is a single arg, so `"NET RADIO"` must be quoted — say so in Example, and also accept `netradio`). Getters print e.g. `{"volume":25}`, `{"mute":false}`, `{"input":"SERVER"}`, `{"power":"On"}`; `volume up|down` prints `{"ok":true,"volume":26}`.
- [ ] **Step 1: Write failing tests** in `cli_test.go` with helper `runCLI(t, fake, args...) (stdout, stderr string, code int)`:
  - `TestStatusJSON`: `status` → stdout `{"power":"On","volume":25,"mute":false,"input":"SERVER"}\n`, code 0; `--pretty status` → indented.
  - `TestHostRequired`: no flag, no env → code 2, stderr JSON `code:"usage"`; env `YAMAHA_HOST` set → OK.
  - `TestUnreachable` (Review Focus 1): `--host 127.0.0.1:1 --timeout 200ms status` (no test options) → code 3, stderr has `"code":"network"`, finishes < 2s.
  - `TestStandbyError` (Review Focus 3): fake answers RC 4 to `volume set 20` → code 1, stderr `"code":"standby"`, stdout empty.
  - `TestVolumeSetValidation`: `volume set 150` → code 2; `volume set abc` → code 2.
  - `TestInputSet`: `input set netradio` → PUT `NET RADIO`, stdout `{"ok":true}`.
  - `TestHelpEverywhere`: walk all commands of the root; each has non-empty `Short`, `Long`, `Example`; `run(["--help"])` and `run(["volume","set","--help"])` → code 0, stdout contains `Usage:`.
- [ ] **Step 2: Run** `go test ./internal/cli/` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./... && go build -o /dev/null ./cmd/yamaha-np` — PASS.
- [ ] **Step 5: Commit** — `feat(cli): root command, JSON output, main zone commands`

### Task 9: CLI tuner, playback, menu, stream, system, raw commands

**Files:** Create `internal/cli/tuner.go`, `playback.go`, `menu.go`, `stream.go`, `system.go`; extend `cli_test.go`.

**Interfaces:**
- Consumes: Tasks 3–7, Task 8 helpers.
- Produces the remaining tree from the spec:
  - `tuner info|presets|config` (reads); `tuner preset <1-39|next|prev>`, `tuner freq <MHz>`, `tuner step up|down`, `tuner seek up|down` — each with `--switch` → `EnsureInput(ctx,"TUNER",switch)` first. `preset` prints `{"ok":true,"preset":23}`; `step`/`seek` print `{"ok":true,"tuner":<TunerInfo>}`.
  - top-level `play`, `pause`, `stop`, `next` (Skip Fwd), `prev` (Skip Rev), `nowplaying` — `--source` flag (`NormalizeSource`).
  - `shuffle on|off`, `repeat off|one|all` — `--switch` ensures SERVER.
  - `menu list|jump <N>|select <N>|open <1-8>|back` — `--source netradio|server`; print the resulting `MenuPage`.
  - `stream play <URL> [--title T]`, `stream stop`, `stream state`.
  - `system info`, `system network-standby` (`{"network_standby":true}`).
  - `raw get|put <XML-fragment>` → `RawResult`.
  - [HA]/unverified markers in `Long`: mute, play/pause/stop/next/prev, shuffle, repeat, menu open/back, system info, `tuner step down` (unverified).
- [ ] **Step 1: Write failing tests:**
  - `TestTunerPresetNeedsTuner`: current SERVER, `tuner preset 5` → code 1, `"code":"unsupported_on_input"`, no Preset PUT; with `--switch` → Input PUT TUNER then Preset PUT 5, code 0.
  - `TestTunerPresetsJSON` → stdout array of 39 objects, first `{"preset":1,"band":"FM","freq":87.9,"unit":"MHz"}`.
  - `TestNextUsesCurrentInput`: current SERVER, `next` → `<SERVER><Play_Control><Playback>Skip Fwd</Playback></Play_Control></SERVER>`.
  - `TestMenuSelectCLI`: `menu select 11 --source netradio` → Jump_Line 11, Direct_Sel Line_3, stdout is MenuPage JSON.
  - `TestStreamPlayHTTPS`: `stream play https://x` → code 2.
  - `TestRawCLI`: `raw get '<Main_Zone><Volume><Lvl>GetParam</Lvl></Volume></Main_Zone>'` → stdout `{"rc":0,"body":"…"}`.
  - `TestHelpEverywhere` from Task 8 now covers the new commands automatically — must still pass.
- [ ] **Step 2: Run** `go test ./internal/cli/` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./... && go vet ./...` — PASS.
- [ ] **Step 5: Commit** — `feat(cli): tuner, playback, menu, stream, system and raw commands`

### Task 10: README and real-receiver smoke check

**Files:** Modify `README.md`.

- [ ] **Step 1: Update README:** install (`go install github.com/sermojohn/yamaha-np-cli/cmd/yamaha-np@latest`), `--host` / `YAMAHA_HOST`, output contract + exit codes, the morning-radio recipe rewritten as CLI commands (`power on && volume set 25 && input set tuner && tuner preset 1`), a command overview, and a manual smoke checklist (read-only first: `status`, `tuner presets`, `stream state`, `system info`).
- [ ] **Step 2: Smoke run (read-only only)** against `YAMAHA_HOST=192.168.1.15`: `go run ./cmd/yamaha-np status`, `tuner info`, `tuner presets`, `nowplaying`, `stream state`, `system info`, `--help`. Expected: valid JSON matching the fixtures' shapes, exit 0. Do **not** run any state-changing command without the user's go-ahead.
- [ ] **Step 3: Commit** — `docs: README usage for yamaha-np`
