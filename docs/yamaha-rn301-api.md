# Yamaha R-N301 — HTTP control API (YNC XML)

Reference for controlling a Yamaha R-N301 network receiver over the LAN,
intended as the specification for this CLI. Commands come from these sources,
marked per command:

- **Captured** (no mark): extracted from packet captures of the Yamaha phone
  app talking to an R-N301 (2026-11-29) and accepted by the receiver
  (`RC="0"`).
- **[HA]**: taken from the Home Assistant R-N301 integration,
  [rihokirss/homeasisstant-rn301](https://github.com/rihokirss/homeasisstant-rn301/tree/main/custom_components/yamaha_rn301)
  (commit `b9fe92b`, 2026-10-22). Written for this model, but not yet tried
  against a real receiver by us.
- **[tested]**: in neither source, worked out and tested directly on an
  R-N301 (2026-11-30).
- *Unverified*: inferred, in neither source.

| Field | Value |
|-------|-------|
| Model | Yamaha R-N301 network receiver |
| Address | The receiver's LAN IP (below: `$HOST`, e.g. `192.168.1.15`) |
| API | Yamaha YNC XML API, plain HTTP, no authentication |
| Endpoint | `POST http://$HOST/YamahaRemoteControl/ctrl` |
| Stream URLs | UPnP AVTransport (SOAP), `POST http://$HOST:8080/AVTransport/ctrl` — see [Play a stream URL](#play-a-stream-url-tested) |
| Content-Type | `text/xml; charset="utf-8"` |
| Network Standby | Must be `On` (receiver setting) for power-on over the network |

## How the API works

Every command is a POST to the same URL. The XML body says what to do:

```xml
<?xml version="1.0" encoding="utf-8"?>
<YAMAHA_AV cmd="PUT">…set something…</YAMAHA_AV>
<YAMAHA_AV cmd="GET">…<Item>GetParam</Item>…</YAMAHA_AV>
```

The reply is `<YAMAHA_AV rsp="PUT|GET" RC="0">…</YAMAHA_AV>`:

| Reply | Meaning |
|-------|---------|
| HTTP 200, `RC="0"` | Accepted — though the receiver sometimes ignores an accepted command (see the timing notes below) |
| `RC="3"` | Value not accepted, e.g. volume outside 0–100 [HA] |
| `RC="4"` | Receiver is in standby — also for ~0.5 s right after power-on [HA] |
| HTTP 400 | The current input has no such command, e.g. shuffle on Spotify [HA] |

## Shell helper

`yput` sets, `yget` reads:

```bash
YAMAHA=http://$HOST/YamahaRemoteControl/ctrl
yx()   { curl -s "$YAMAHA" -H 'Content-Type: text/xml; charset="utf-8"' \
           -d "<?xml version=\"1.0\" encoding=\"utf-8\"?><YAMAHA_AV cmd=\"$1\">$2</YAMAHA_AV>"; echo; }
yput() { yx PUT "$1"; }
yget() { yx GET "$1"; }
```

Pipe a reply through `| xmllint --format -` to make it readable.

## Commands — set (PUT)

### Power

```bash
yput '<System><Power_Control><Power>On</Power></Power_Control></System>'
yput '<System><Power_Control><Power>Standby</Power></Power_Control></System>'
```

After power-on, wait before sending further commands: the receiver answers
`RC="4"` for ~0.5 s [HA]. A scheduled job that powers on and then sets
volume waits 6 s to be safe, and that works reliably.

### Volume

Plain integer, **not dB**: `Exp` is `0`, `Unit` is empty. Range **0–100**;
values outside are refused with `RC="3"` [HA]. Seen in use: 20–25.

```bash
yput '<Main_Zone><Volume><Lvl><Val>25</Val><Exp>0</Exp><Unit></Unit></Lvl></Volume></Main_Zone>'
```

### Mute [HA]

```bash
yput '<Main_Zone><Volume><Mute>On</Mute></Volume></Main_Zone>'
yput '<Main_Zone><Volume><Mute>Off</Mute></Volume></Main_Zone>'
```

### Input

| `Input_Sel` value | Source | `Play_Info` tag |
|-------------------|--------|-----------------|
| `TUNER` | FM/AM radio | `Tuner` |
| `NET RADIO` | Internet radio (vTuner) | `NET_RADIO` |
| `Spotify` | Spotify Connect | `Spotify` |
| `SERVER` [HA] | DLNA media server | `SERVER` |
| `AirPlay` [HA] | AirPlay | `AirPlay` |
| `CD` [HA] | CD input | — |
| `OPTICAL` [HA] | Optical digital in | — |
| `COAXIAL` [HA] | Coaxial digital in | — |
| `LINE1`, `LINE2`, `LINE3` [HA] | Analogue line inputs | — |

```bash
yput '<Main_Zone><Input><Input_Sel>TUNER</Input_Sel></Input></Main_Zone>'
yput '<Main_Zone><Input><Input_Sel>NET RADIO</Input_Sel></Input></Main_Zone>'
yput '<Main_Zone><Input><Input_Sel>Spotify</Input_Sel></Input></Main_Zone>'
```

The `Play_Info` tag is the element used for that source's commands below;
note `NET RADIO` (input) vs `NET_RADIO` (tag) and `TUNER` vs `Tuner`.

### Tuner preset

`1`–`39` (whatever is stored, see `Preset_Sel_Item` in the read table).
Input must be `TUNER`.

The tuner **ignores** a preset selection (still answering `RC="0"`) for
~0.7 s after the input is switched to `TUNER` — wait ≥ 1 s in between [HA].
For next / previous preset there is no command: read `Preset_Sel_Item` and
`Play_Info`, then select the neighbour.

```bash
yput '<Tuner><Play_Control><Preset><Preset_Sel>22</Preset_Sel></Preset></Play_Control></Tuner>'
```

### Tuner frequency, step and seek

Input must be `TUNER`. All of these switch `Search_Mode` from `Preset` to
`Tuning`; selecting a preset switches it back.

Tune to a frequency — `Val` is MHz × 100 (`10250` = 102.50 MHz), within
87.50–108.00 in 0.05 MHz steps:

```bash
yput '<Tuner><Play_Control><Tuning><Freq><FM><Val>10250</Val><Exp>2</Exp><Unit>MHz</Unit></FM></Freq></Tuning></Play_Control></Tuner>'
```

Step one increment (0.05 MHz), e.g. 102.80 → 102.85:

```bash
yput '<Tuner><Play_Control><Tuning><Freq><FM><Val>Up</Val><Exp>2</Exp><Unit>MHz</Unit></FM></Freq></Tuning></Play_Control></Tuner>'
yput '<Tuner><Play_Control><Tuning><Freq><FM><Val>Down</Val><Exp>2</Exp><Unit>MHz</Unit></FM></Freq></Tuning></Play_Control></Tuner>'   # unverified
```

Seek to the next / previous station with a signal (took ~1 s each in the
capture, e.g. 102.85 → 103.10 → 103.80 → 104.20):

```bash
yput '<Tuner><Play_Control><Tuning><Freq><FM><Val>Auto Up</Val><Exp>2</Exp><Unit>MHz</Unit></FM></Freq></Tuning></Play_Control></Tuner>'
yput '<Tuner><Play_Control><Tuning><Freq><FM><Val>Auto Down</Val><Exp>2</Exp><Unit>MHz</Unit></FM></Freq></Tuning></Play_Control></Tuner>'
```

While a seek runs, `Tuner/Play_Info` reports `<Current><Val>Auto Up</Val>`
(or `Auto Down`) instead of a frequency; poll until it shows a number again.

### Playback [HA]

For `NET_RADIO`, `SERVER`, `Spotify` and `AirPlay` (use the `Play_Info` tag
of the current input). Values: `Play`, `Pause`, `Stop`, `Skip Fwd`, `Skip Rev`.

```bash
yput '<NET_RADIO><Play_Control><Playback>Play</Playback></Play_Control></NET_RADIO>'
yput '<SERVER><Play_Control><Playback>Pause</Playback></Play_Control></SERVER>'
yput '<Spotify><Play_Control><Playback>Skip Fwd</Playback></Play_Control></Spotify>'
```

`Play_Info` may report the old `Playback_Info` for ~0.1 s afterwards. On
`SERVER`, `Play` after `Stop` is ignored — select the track again in the menu.

### Shuffle and repeat [HA]

`SERVER` only (other inputs answer HTTP 400). Shuffle `On` / `Off`; repeat
`Off` / `One` / `All`. Current values are in `SERVER/Play_Info/Play_Mode`.

```bash
yput '<SERVER><Play_Control><Play_Mode><Shuffle>On</Shuffle></Play_Mode></Play_Control></SERVER>'
yput '<SERVER><Play_Control><Play_Mode><Repeat>All</Repeat></Play_Mode></Play_Control></SERVER>'
```

### Menus — NET RADIO and SERVER

The internet-radio and media-server inputs are browsed as menus (tag
`NET_RADIO` or `SERVER`; the input must be selected). Read the menu with
`List_Info` (see the read table); it shows **one page of 8 lines**, always
named `Line_1`–`Line_8`, plus `Menu_Layer`, `Current_Line` and `Max_Line`.
Each line's `Attribute` is `Container` (folder), `Item` (station / track) or
`Unselectable`.

Jump to absolute line *N* of the whole list — moves to the page holding it:

```bash
yput '<NET_RADIO><List_Control><Jump_Line>9</Jump_Line></List_Control></NET_RADIO>'
```

Open / play line 1–8 **of the page shown** [HA] — a folder opens, a station or
track starts playing:

```bash
yput '<NET_RADIO><List_Control><Direct_Sel>Line_1</Direct_Sel></List_Control></NET_RADIO>'
```

Back up one menu level [HA]:

```bash
yput '<NET_RADIO><List_Control><Cursor>Return</Cursor></List_Control></NET_RADIO>'
```

To pick item *N* of a list: `Jump_Line` *N*, wait until ready, then
`Direct_Sel` `Line_((N-1) % 8 + 1)` [HA]. Timing [HA]:

- After any menu command, poll `List_Info` until `Menu_Status` is `Ready`
  (not `Busy`) — a page takes ~0.5 s, a waking media server several seconds.
  Commands sent while `Busy` answer `RC="0"` but are ignored.
- The receiver occasionally ignores a `Jump_Line`; it is absolute, so resend
  it if `Current_Line` has not moved after ~2 s.
- Net radio text arrives UTF-8 read as Latin-1 (`PÃ¤ev` for `Päev`), and `&`
  is escaped twice (`&amp;amp;`).

### Play a stream URL [tested]

The receiver is also a standard DLNA renderer (UPnP `MediaRenderer`,
description at `http://$HOST:8080/MediaRenderer/desc.xml`). Its
AVTransport service plays any internet radio URL you give it. This is a
separate SOAP API on **port 8080**, not the YNC API above.

The renderer accepts only **MP3**, **WMA** and LPCM (`audio/L16`), no AAC.
Three things are required, otherwise the URL is refused:

| Requirement | If missing |
|-------------|------------|
| Input is `SERVER` | UPnP error `501` Action Failed |
| URL is `http://` — the receiver cannot do HTTPS | UPnP error `600` |
| DIDL-Lite metadata naming the format (`audio/mpeg`) | UPnP error `714` |

`Play` without an accepted URL answers `701` Transition not available.

An http URL that redirects to https cannot work either: the receiver would
have to fetch the https target. For https
streams, serve them as plain http from a machine on the LAN:
`yamaha-np stream relay URL --play`. The relay answers HTTP/1.0 without
chunked encoding and with `Content-Type: audio/mpeg`.

YouTube serves audio only as Opus/WebM or AAC/M4A, neither of which the
renderer plays, so the relay converts it: for a YouTube link it runs
`yt-dlp -f bestaudio -o - URL | ffmpeg -i pipe:0 -c:a libmp3lame -b:a 192k -f mp3 pipe:1`
and serves the MP3 the same way. The video is resolved again on every
connection (the extracted media URLs expire), and the receiver reading at
playback speed paces the conversion.

`yplay URL [title]` handles the prerequisites: powers on from standby (6 s
wait), switches the input to `SERVER` if needed (3 s wait), hands over the
URL, plays, and waits up to 15 s for the state `PLAYING`. The title shows on
the receiver as the song name. Add it to the shell helper above (works in
zsh and bash):

```bash
YAMAHA_AVT=http://$HOST:8080/AVTransport/ctrl
yavt() {   # yavt Action 'args-xml' — UPnP AVTransport call, prints the reply
  curl -s -m 15 "$YAMAHA_AVT" -H 'Content-Type: text/xml; charset="utf-8"' \
    -H "SOAPACTION: \"urn:schemas-upnp-org:service:AVTransport:1#$1\"" \
    -d "<?xml version=\"1.0\"?><s:Envelope xmlns:s=\"http://schemas.xmlsoap.org/soap/envelope/\" s:encodingStyle=\"http://schemas.xmlsoap.org/soap/encoding/\"><s:Body><u:$1 xmlns:u=\"urn:schemas-upnp-org:service:AVTransport:1\"><InstanceID>0</InstanceID>$2</u:$1></s:Body></s:Envelope>"
}
yplay() {  # yplay URL [title] — power on, input SERVER, play an MP3 stream URL
  local url=$1 title=${2:-Stream} xesc r i
  [ -n "$url" ] || { echo "usage: yplay URL [title]"; return 2; }
  case $url in https://*) echo "yplay: https is refused (UPnP 600) — use the http:// URL"; return 2;; esac
  xesc() { printf '%s' "$1" | sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g' -e 's/"/\&quot;/g'; }

  # 1. Power on if in standby, then wait for the receiver to accept commands.
  if yget '<Main_Zone><Basic_Status>GetParam</Basic_Status></Main_Zone>' | grep -q '<Power>Standby<'; then
    yput '<System><Power_Control><Power>On</Power></Power_Control></System>' >/dev/null; sleep 6
  fi
  # 2. The renderer only takes a URL while the input is SERVER.
  if ! yget '<Main_Zone><Input><Input_Sel>GetParam</Input_Sel></Input></Main_Zone>' | grep -q '<Input_Sel>SERVER<'; then
    yput '<Main_Zone><Input><Input_Sel>SERVER</Input_Sel></Input></Main_Zone>' >/dev/null; sleep 3
  fi
  # 3. Hand over the URL. The DIDL-Lite metadata (format = MP3) is required: without it, UPnP 714.
  local didl="<DIDL-Lite xmlns=\"urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/\" xmlns:dc=\"http://purl.org/dc/elements/1.1/\" xmlns:upnp=\"urn:schemas-upnp-org:metadata-1-0/upnp/\"><item id=\"1\" parentID=\"0\" restricted=\"1\"><dc:title>$(xesc "$title")</dc:title><upnp:class>object.item.audioItem.musicTrack</upnp:class><res protocolInfo=\"http-get:*:audio/mpeg:DLNA.ORG_PN=MP3\">$(xesc "$url")</res></item></DIDL-Lite>"
  r=$(yavt SetAVTransportURI "<CurrentURI>$(xesc "$url")</CurrentURI><CurrentURIMetaData>$(xesc "$didl")</CurrentURIMetaData>")
  case $r in *errorCode*) echo "yplay: SetAVTransportURI failed, UPnP error $(printf '%s' "$r" | sed -n 's/.*<errorCode>\([0-9]*\).*/\1/p')"; return 1;; esac
  # 4. Play, then wait up to 15 s for the stream to start.
  yavt Play '<Speed>1</Speed>' >/dev/null
  for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do
    sleep 1
    yavt GetTransportInfo '' | grep -q 'CurrentTransportState>PLAYING<' && { echo "yplay: playing $title"; return 0; }
  done
  echo "yplay: not playing after 15 s (state: $(yavt GetTransportInfo '' | sed -n 's/.*<CurrentTransportState>\([A-Z_]*\).*/\1/p'))"; return 1
}
```

**Quote the URL** — zsh treats the `?` in a URL as a wildcard and fails with
`no matches found`:

```bash
yplay 'http://antares.dribbcast.com/proxy/kiss961?mp=/stream' 'KISS FM 96.1'
yavt Stop ''              # stop
yavt GetTransportInfo ''  # state: PLAYING / STOPPED / TRANSITIONING / NO_MEDIA_PRESENT
```

While a stream plays, `SERVER/Play_Info` reports `Playback_Info` `Play` and
the title as `Song`. Volume and mute use the normal `Main_Zone` commands.

Check a new station before using it: `curl -sI 'URL'` should answer
`Content-Type: audio/mpeg` over plain `http://`.

| Station | URL | Format |
|---------|-----|--------|
| KISS FM 96.1 | `http://antares.dribbcast.com/proxy/kiss961?mp=/stream` | MP3 192 kbps (Shoutcast; https also served, but the receiver can't use it) |

## Commands — read (GET)

| Read | Body | Returns |
|------|------|---------|
| Overall status | `<Main_Zone><Basic_Status>GetParam</Basic_Status></Main_Zone>` | Power, volume, mute, input |
| Volume | `<Main_Zone><Volume><Lvl>GetParam</Lvl></Volume></Main_Zone>` | `<Val>21</Val>` |
| Input | `<Main_Zone><Input><Input_Sel>GetParam</Input_Sel></Input></Main_Zone>` | `TUNER` / `NET RADIO` / `Spotify` |
| Tuner now playing | `<Tuner><Play_Info>GetParam</Play_Info></Tuner>` | Search mode (`Preset` / `Tuning`), preset, band, frequency, RDS station name, signal |
| Tuner presets | `<Tuner><Play_Control><Preset><Preset_Sel_Item>GetParam</Preset_Sel_Item></Preset></Play_Control></Tuner>` | All presets with frequencies (and RDS name when known) |
| Tuner range | `<Tuner><Config>GetParam</Config></Tuner>` | FM 87.50–108.00 MHz (0.05 step), AM 531–1611 kHz (9 step), RDS |
| Net radio now playing | `<NET_RADIO><Play_Info>GetParam</Play_Info></NET_RADIO>` | Station, song, playback state |
| Net radio menu | `<NET_RADIO><List_Info>GetParam</List_Info></NET_RADIO>` | Current menu, 8 lines, cursor |
| Net radio ready | `<NET_RADIO><Config>GetParam</Config></NET_RADIO>` | `Ready` / `Not Ready` |
| Spotify now playing | `<Spotify><Play_Info>GetParam</Play_Info></Spotify>` | Artist, album, track, playback state |
| Media server now playing [HA] | `<SERVER><Play_Info>GetParam</Play_Info></SERVER>` | Artist, album, song, playback state, play time, `Play_Mode` (shuffle / repeat) |
| Media server menu [HA] | `<SERVER><List_Info>GetParam</List_Info></SERVER>` | As net radio menu |
| AirPlay now playing [HA] | `<AirPlay><Play_Info>GetParam</Play_Info></AirPlay>` | Artist, album, song, playback state |
| System info [HA] | `<System><Config>GetParam</Config></System>` | `System_ID` (serial, also the UPnP serial), firmware `Version` |
| Network Standby | `<System><Misc><Network><Network_Standby>GetParam</Network_Standby></Network></Misc></System>` | `On` / `Off` |

Example: `yget '<Main_Zone><Basic_Status>GetParam</Basic_Status></Main_Zone>'`

Frequencies use `Val` + `Exp`: `<Val>10280</Val><Exp>2</Exp>` = 102.80 MHz.

## Recipes

Morning radio — on, volume 25, tuner preset 1:

```bash
yput '<System><Power_Control><Power>On</Power></Power_Control></System>'; sleep 6
yput '<Main_Zone><Volume><Lvl><Val>25</Val><Exp>0</Exp><Unit></Unit></Lvl></Volume></Main_Zone>'
yput '<Main_Zone><Input><Input_Sel>TUNER</Input_Sel></Input></Main_Zone>'; sleep 2
yput '<Tuner><Play_Control><Preset><Preset_Sel>1</Preset_Sel></Preset></Play_Control></Tuner>'
```

```

## Finding more commands

- **Full command tree:** `curl -s http://$HOST/YamahaRemoteControl/desc.xml | xmllint --format - | less`
  (not yet fetched).
- **Home Assistant integration:** [rihokirss/homeasisstant-rn301](https://github.com/rihokirss/homeasisstant-rn301/tree/main/custom_components/yamaha_rn301)
  — `media_player.py` holds every command it sends and the receiver's timing
  quirks; `api.py` the system info read.
- **Capture the app:** sniff phone → receiver traffic (filter on the
  receiver's IP + TCP 80, save a pcap), then extract the request bodies.
  Wireshark 4.6 prints `http.file_data` as hex, hence `xxd -r -p`:
