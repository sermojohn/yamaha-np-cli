# yamaha-np-cli
This is a reference (not official) CLI for Yamaha R-N301 Network Player. It can be used as a tool or for creating other apps that provide similar functionality.

The receiver's HTTP control API (YNC XML), which this CLI implements, is documented in [docs/yamaha-rn301-api.md](docs/yamaha-rn301-api.md).

<p align="center">
  <img src="public/images/r-n301-silver.jpg" alt="Yamaha R-N301, silver" width="60%">
</p>

## Install

```bash
go install github.com/sermojohn/yamaha-np-cli/cmd/yamaha-np@latest
```

Or build from a checkout: `go build -o yamaha-np ./cmd/yamaha-np`.

## Usage

Give the receiver's IP with `--host` once. It is saved in the config file,
so later commands need no address:

```bash
yamaha-np --host 192.168.1.15 status
yamaha-np status
```

The address is taken from `--host`, then `YAMAHA_HOST`, then the saved host.
A `--host` is saved only when the command reached the receiver (an
unreachable address is not saved); `YAMAHA_HOST` is never saved.

### Config file

`$YAMAHA_NP_CONFIG`, or `yamaha-np/config.json` in the user config directory
(`~/Library/Application Support` on macOS, `~/.config` on Linux).
`yamaha-np config show` prints its path and content:

```json
{
  "host": "192.168.1.15",
  "stations": [
    {"name": "Zeppelin", "url": "http://radiostreaming.ert.gr/ert-zeppelin"}
  ],
  "localstore": [
    {"name": "ERA Sport", "freq": 101.8}
  ]
}
```

Every command and subcommand has a help page: `yamaha-np --help`,
`yamaha-np tuner --help`, `yamaha-np tuner seek --help`.

### Output

Every command prints JSON on stdout. Set commands print `{"ok":true}`
(some add the result, e.g. `{"ok":true,"volume":26}`). Errors go to stderr
as JSON:

```json
{"error":"receiver is in standby or not ready (RC 4)","code":"standby","rc":4}
```

| Exit code | Meaning |
|-----------|---------|
| 0 | Success |
| 1 | Receiver error: value rejected, standby, unsupported on the current input, gave up waiting |
| 2 | Usage error: bad arguments, missing `--host`, value out of range |
| 3 | Network error: receiver unreachable |

Error `code` values: `standby`, `invalid_value`, `unsupported_on_input`,
`upnp` (adds `upnp_code`), `timeout`, `network`, `usage`, `protocol`.

Global flags: `--host`, `--timeout` (per request, default `5s`), `--pretty`
(indented JSON), `--no-wait` (skip the built-in waits below).

### Commands

| Command | What it does |
|---------|--------------|
| `status` | Power, volume, mute, input |
| `power on\|standby\|get` | `on` waits 6 s after leaving standby |
| `volume get\|set <0-100>\|up\|down [--step N]` | Plain 0–100, not dB |
| `mute on\|off\|get` | |
| `input get\|set <input>` | `tuner`, `netradio`, `spotify`, `server`, `airplay`, `cd`, `optical`, `coaxial`, `line1-3`; waits 1 s (TUNER) / 3 s (SERVER) after a switch |
| `tuner info\|presets\|config` | Tuner state, stored presets, band ranges |
| `tuner preset <1-39\|next\|prev>` | Switches the input to TUNER first if needed |
| `tuner freq <MHz>`, `tuner step up\|down`, `tuner seek up\|down` | FM; switches to TUNER first if needed; seek waits until a station is found |
| `tuner localstore list\|add <name> [MHz]\|remove <name>` | Named FM frequencies in the config file; `add` without MHz stores the current frequency |
| `tuner localstore tune <name>` | Tune to a stored frequency; switches to TUNER first if needed |
| `play`, `pause`, `stop`, `next`, `prev` | Current input or `--source` |
| `nowplaying [--source S]` | What is playing |
| `shuffle on\|off`, `repeat off\|one\|all` | Media server (SERVER) only |
| `menu list\|jump <N>\|select <N>\|open <1-8>\|back` | Browse NET RADIO / SERVER menus |
| `stream play <URL\|name> [--title T]`, `stream stop`, `stream state` | Play an http MP3/WMA URL or a saved station via UPnP; an argument containing `://` is a URL, anything else a station name |
| `system info`, `system network-standby` | Model, serial, firmware; Network Standby |
| `raw get\|put '<xml-fragment>'` | Send any YNC fragment |
| `stream relay <URL\|name> [--listen :8000] [--play] [--title T] [--cookies-from-browser B]` | Serve an https stream (or an http one that redirects to https) as plain http from this machine, so the receiver can play it; YouTube links are played as audio (needs `yt-dlp` and `ffmpeg`); runs until Ctrl-C |
| `stream list\|add <name> <URL>\|remove <name>` | Saved network stations (http stream URLs) in the config file; no receiver needed |
| `config show` | Config file path, saved host, stations and tuner local store |

Commands marked [HA] in their help come from the Home Assistant R-N301
integration and have not been verified on a real receiver yet.

### Recipes

Morning radio — on, volume 25, tuner preset 1 (each command waits as needed):

```bash
yamaha-np power on && yamaha-np volume set 25 && yamaha-np input set tuner && yamaha-np tuner preset 1
```

Play an internet radio stream:

```bash
yamaha-np stream play 'http://antares.dribbcast.com/proxy/kiss961?mp=/stream' --title 'KISS FM 96.1'
```

Save it as a station and play it by name (names match case-insensitively):

```bash
yamaha-np stream add 'KISS FM' 'http://antares.dribbcast.com/proxy/kiss961?mp=/stream'
yamaha-np stream play 'kiss fm'
```

Play an https-only stream (or one whose http URL redirects to https) through
a relay on this machine. The machine must stay on while it plays; allow
incoming connections if the firewall asks:

```bash
yamaha-np stream relay 'https://example.com/live.mp3' --play --title 'My Station'
```

Play a YouTube video's audio the same way. The relay extracts it with
`yt-dlp` and converts it to MP3 with `ffmpeg` (`brew install yt-dlp ffmpeg`):

```bash
yamaha-np stream relay 'https://www.youtube.com/watch?v=VIDEO' --play
```

If YouTube answers "Sign in to confirm you're not a bot", let yt-dlp use the
cookies of a browser where you are signed in to YouTube. The choice is saved
in the config file, so it is needed once (`--cookies-from-browser none`
clears it):

```bash
yamaha-np stream relay 'https://www.youtube.com/watch?v=VIDEO' --play --cookies-from-browser firefox
```

Store an FM frequency under a name and tune to it later:

```bash
yamaha-np tuner localstore add 'ERA Sport' 101.8
yamaha-np tuner localstore tune 'era sport'
```

## As a Go library

The receiver client is in `pkg/rn301`:

```go
c := rn301.New("192.168.1.15")
st, err := c.Status(ctx)
err = c.SetVolume(ctx, 25)
```

## Troubleshooting

- **`no route to host` on macOS while `curl` works:** macOS blocks
  non-Apple programs from the local network until allowed. Enable the app
  you run `yamaha-np` from (Terminal, iTerm, VS Code, …) in System Settings →
  Privacy & Security → Local Network.
- **`power on` does nothing:** the receiver's Network Standby must be On
  (`yamaha-np system network-standby`).

## Smoke check against a receiver

Read-only, safe to run any time:

```bash
yamaha-np status
yamaha-np tuner presets
yamaha-np nowplaying
yamaha-np stream state
yamaha-np system info
```

## Development

```bash
go test ./...
```

Tests run against a fake receiver built from replies captured from a real
R-N301 (`pkg/rn301/testdata`); no test talks to a real device.
