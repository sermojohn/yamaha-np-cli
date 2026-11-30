# yamaha-np-cli — design

Date: 2026-11-30
Status: draft, awaiting approval

## Intent

A Go command-line tool that controls a Yamaha R-N301 network receiver over
the LAN. The user gives it the receiver's IP address; every operation in
[docs/yamaha-rn301-api.md](../../yamaha-rn301-api.md) is a subcommand. Output
is JSON, so the tool can be driven by scripts, scheduled jobs and other
programs. The README also positions the project as a base for other apps, so
the receiver logic lives in an importable Go package, separate from the CLI.

## Goals

- Every command in the API doc reachable as a CLI subcommand.
- `--help` / `-h` on the root command and on every subcommand, with
  descriptions, accepted values and examples.
- JSON on stdout for every command; JSON errors on stderr with a non-zero
  exit code.
- Commands are reliable when run back-to-back in a script: the receiver's
  known timing quirks (from the API doc) are handled inside the commands.
- An importable package (`pkg/rn301`) with a typed Go API that the CLI is a
  thin layer over.

## Non-goals

- Device discovery (SSDP/UPnP search). The IP is always given.
- Human-friendly table/text output. JSON only.
- Multi-zone, other Yamaha models, AM band tuning, HTTPS.
- A daemon, TUI or interactive mode.
- Config beyond the last host and saved stations. The config file
  (`$YAMAHA_NP_CONFIG` or `<user config dir>/yamaha-np/config.json`) holds
  only the last `--host` that reached the receiver and named http stream
  stations (`station list|add|remove|play`, `config show`).

## Anti-goals

- A command that answers success while the receiver silently ignored it
  because it was sent too early. Where the doc names a wait or a ready-state
  to poll, the command waits/polls.
- Leaking raw YNC XML into the JSON output. Output is parsed into named
  fields. (A `raw` escape hatch is the one exception, see below.)

## Constraints

- Go 1.26 (installed toolchain). Module `github.com/sermojohn/yamaha-np-cli`.
- Dependencies: `github.com/spf13/cobra` only. XML via `encoding/xml`,
  HTTP via `net/http`.
- YNC API: `POST http://$HOST/YamahaRemoteControl/ctrl`,
  `Content-Type: text/xml; charset="utf-8"`, no auth.
- UPnP AVTransport: `POST http://$HOST:8080/AVTransport/ctrl` (SOAP), used
  only for stream playback.

## Approaches considered

- **A. Cobra + separate client package — chosen.** Cobra generates help for
  the root and every nested subcommand, validates flags, and supports a
  persistent `--host` flag. One dependency.
- B. Standard library only. No dependencies, but hand-written dispatch and
  help for ~40 commands, which drifts out of sync.
- C. urfave/cli. Comparable, less common, clunkier nested help.

The user chose A.

## Layout

```
cmd/yamaha-np/main.go          entry point, calls cli.Execute()
internal/cli/                  cobra commands, one file per group
  root.go  power.go  volume.go  input.go  tuner.go  playback.go
  menu.go  stream.go  system.go  raw.go  output.go
pkg/rn301/                     importable client
  client.go     YNC transport: Put/Get, RC handling, errors
  avt.go        UPnP AVTransport SOAP client
  types.go      typed results (Status, TunerInfo, MenuPage, …)
  power.go volume.go input.go tuner.go playback.go menu.go stream.go system.go
  text.go       net-radio text repair (Latin-1 mojibake, double-escaped &)
```

Binary name: `yamaha-np`.

## Global flags and behaviour

| Flag | Env | Default | Meaning |
|------|-----|---------|---------|
| `--host` | `YAMAHA_HOST` | — (required) | Receiver IP or hostname |
| `--timeout` | — | `5s` | Per-HTTP-request timeout |
| `--no-wait` | — | false | Skip built-in waits/polls (for callers that manage timing) |

Missing host → JSON error, exit code 2.

## Output contract

- Read commands: a JSON object with the parsed fields, e.g.
  `{"power":"On","volume":25,"mute":false,"input":"TUNER"}`.
- Set commands: `{"ok":true}`, plus the resulting state where it is cheap to
  read back (e.g. `tuner seek` returns the frequency it landed on).
- Errors on stderr: `{"error":"<message>","code":"<kind>","rc":<n>}`.

| Exit code | Meaning |
|-----------|---------|
| 0 | Success |
| 1 | Receiver/protocol error (RC≠0, HTTP 400, UPnP error, timeout waiting for ready) |
| 2 | Usage error (bad args, missing host, value out of range) |
| 3 | Network error (cannot reach receiver) |

Error kinds: `standby` (RC 4), `invalid_value` (RC 3),
`unsupported_on_input` (HTTP 400), `upnp` (with UPnP `errorCode`),
`timeout`, `network`, `usage`.

JSON is compact by default; `--pretty` (global) indents it.

## Command tree

Values are validated client-side before sending where the doc gives a range.
Commands marked [HA] or *unverified* in the API doc say so in their help text.

```
yamaha-np status                         Basic_Status: power, volume, mute, input
yamaha-np power on|standby|get           on: waits until receiver accepts commands
yamaha-np volume get|set <0-100>|up|down [--step N]
yamaha-np mute on|off|get [HA]
yamaha-np input get|set <INPUT>          INPUT: TUNER, "NET RADIO", Spotify, SERVER,
                                         AirPlay, CD, OPTICAL, COAXIAL, LINE1-3
                                         (case-insensitive; NET_RADIO alias accepted)
yamaha-np tuner info                     Tuner Play_Info
yamaha-np tuner presets                  Preset_Sel_Item list
yamaha-np tuner preset <1-39>|next|prev  waits ≥1 s if input was just switched
yamaha-np tuner freq <87.50-108.00>      MHz, snapped/validated to 0.05 steps
yamaha-np tuner step up|down             0.05 MHz (down: unverified)
yamaha-np tuner seek up|down             polls until a frequency is reported
yamaha-np tuner config                   Tuner Config (ranges)
yamaha-np play | pause | stop | next | prev   [HA]
                                         acts on the current input's Play_Info tag;
                                         --source to override
yamaha-np nowplaying [--source S]        Play_Info for current (or given) input
yamaha-np shuffle on|off  /  repeat off|one|all   [HA], SERVER only
yamaha-np menu list [--source netradio|server]    List_Info page (8 lines)
yamaha-np menu select <N>                absolute item N: Jump_Line → ready →
                                         Direct_Sel Line_((N-1)%8+1)
yamaha-np menu jump <N>                  Jump_Line only
yamaha-np menu open <1-8>                Direct_Sel on the shown page [HA]
yamaha-np menu back                      Cursor Return [HA]
yamaha-np stream play <URL> [--title T]  power on → input SERVER → SetAVTransportURI
                                         (DIDL-Lite, audio/mpeg) → Play → wait PLAYING
yamaha-np stream stop
yamaha-np stream state                   GetTransportInfo + GetMediaInfo (state, URL, title)
yamaha-np system info                    System Config: System_ID, firmware [HA]
yamaha-np system network-standby         Network_Standby get
yamaha-np raw get|put <XML-fragment>     escape hatch: sends the fragment inside
                                         YAMAHA_AV, returns {"rc":n,"body":"<xml>"}
```

`menu` commands default `--source` to the current input if it is NET RADIO or
SERVER, else error `unsupported_on_input`.

## Timing handled inside commands (from the API doc)

| Situation | Behaviour |
|-----------|-----------|
| `power on` | Read Basic_Status first; if already `On`, return at once. If it was `Standby`, send On and wait a fixed 6 s — the only timing proven on this receiver (Basic_Status answers RC 0 even in standby, so it can't be polled for readiness). *Builder's call.* |
| Any command gets RC 4 | Retry every 250 ms for up to 2 s before returning `standby` |
| `input set` | The settle wait lives here, so separate processes (`input set TUNER` then `tuner preset 1`) work: after a change, wait 1 s for TUNER, 3 s for SERVER, 0 for others. No wait if the input was already selected. *Builder's call.* |
| Tuner commands (preset/freq/step/seek) when input ≠ TUNER | Error `unsupported_on_input`. With `--switch`, they switch to TUNER (incl. the 1 s settle) first. Same pattern for playback/menu commands. *Builder's call.* |
| `tuner seek` | Poll Play_Info every 250 ms until Current/Val is numeric, up to 10 s |
| Menu commands | Poll List_Info until Menu_Status = Ready (every 250 ms, up to 15 s) before and after |
| `menu select`/`jump` | If Current_Line unchanged after 2 s, resend Jump_Line once |
| `stream play` | Power on if standby, switch to SERVER if needed (wait 3 s), poll transport state up to 15 s |
| `https://` stream URL | Rejected client-side, usage error |

All waits are skipped with `--no-wait`.

## Library API (pkg/rn301)

```go
c := rn301.New("192.168.1.15", rn301.WithTimeout(5*time.Second))
st, err := c.Status(ctx)           // *Status
err = c.SetVolume(ctx, 25)
err = c.PowerOn(ctx)               // includes ready-wait unless WithNoWait()
info, err := c.TunerInfo(ctx)
err = c.PlayStream(ctx, url, title)
```

All methods take `context.Context`. Errors are `*rn301.Error{Kind, RC,
UPnPCode, Msg}` so the CLI maps them to exit codes and JSON.

## Captured reply shapes (192.168.1.15, 2026-11-30)

Read-only GETs against the real receiver; raw replies are saved and become
`pkg/rn301/testdata/*.xml` fixtures. Findings that shape the parsers:

- **Basic_Status** nests `Power_Control/Power`, `Volume/Lvl/{Val,Exp,Unit}`,
  `Volume/Mute`, `Input/Input_Sel` (+ `Input_Sel_Item_Info` with
  `Src_Name`, icon). It answers `RC="0"` in standby (confirms power-on can't
  be polled for readiness).
- **Feature_Availability** (`Ready` / `Not Ready`) appears in every
  `Play_Info` and `Config`. Inactive inputs report `Not Ready`. Expose it in
  JSON as `ready` (bool); menu/playback commands may use it as a precondition.
- **Tuner Play_Info**: `Search_Mode`, `Preset/Preset_Sel`,
  `Tuning/Band`, `Tuning/Freq/{Current,FM,AM}` (Val/Exp/Unit),
  `Signal_Info/{Tuned,Stereo}` (`Assert`/`Negate` → bool),
  `Meta_Info/{Program_Type,Program_Service,Radio_Text_A,Radio_Text_B,Clock_Time}`.
- **Preset_Sel_Item**: `Item_1`…`Item_40`; `Item_1` is a placeholder
  (`Param` = `No Preset`, `RW` = `R`) and is skipped. Others: `Param` = preset
  number, `Title` = `"22 : FM 102.80 MHz"` → parse to
  `{"preset":22,"band":"FM","freq":102.8,"unit":"MHz"}`.
- **List_Info**: `Menu_Status`, `Menu_Layer`, `Menu_Name`,
  `Current_List/Line_1..8/{Txt,Attribute}`,
  `Cursor_Position/{Current_Line,Max_Line}`.
- **Play_Info** metadata differs per source: NET_RADIO `Station/Album/Song`,
  SERVER & AirPlay `Artist/Album/Song`, Spotify `Artist/Album/Track`. SERVER
  adds `Play_Mode/{Repeat,Shuffle}`; NET_RADIO/SERVER/AirPlay add
  `Play_Time` (seconds). Normalize to one JSON shape with empty fields
  omitted.
- **System Config**: `Model_Name`, `System_ID`, `Version`, and
  `Feature_Existence` (per-source 0/1).
- **Unknown element / unsupported on source**: HTTP 400, empty body.
- **AVTransport**: success is a SOAP envelope; `GetMediaInfo` returns
  `CurrentURI` and escaped DIDL metadata (use it so `stream state` reports the
  URL and title too). Faults are HTTP 500 with
  `s:Fault/detail/UPnPError/{errorCode,errorDescription}`.
- `desc.xml` is **404** on this firmware (1.13/0.05) — not a source of truth.

Not captured (would need set commands): tuner in `Tuning` mode or mid-seek,
a `Busy` menu, a populated net-radio list, RC 3 / RC 4 replies. The builder
derives those fixtures from the captured shapes plus the API doc.

## Testing

- `pkg/rn301`: table-driven tests against an `httptest.Server` that asserts
  the exact XML/SOAP request bodies from the API doc and returns canned
  replies (including RC 3/4, HTTP 400, UPnP errors, Busy menus, seek in
  progress).
- `internal/cli`: tests that run commands against the fake server and check
  stdout JSON, stderr JSON and exit codes; one test that every command has a
  non-empty `Short`, `Long` and `Example`.
- No tests hit a real receiver; a manual smoke checklist goes in the README.

## Left to the builder

- Exact JSON field names for each Play_Info / List_Info shape (snake_case,
  derived from the XML element names).
- Poll intervals and retry details within the limits above.
- README updates: install, `--host`/`YAMAHA_HOST`, command examples.
