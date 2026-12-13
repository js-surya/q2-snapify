# Development playback and setup changes

These notes record the development branch when Snapify replaced the Spotify
launcher on Q2 Pod 2.0.1 and earlier. Since Q2 Pod 2.0.2 Snapify is its own card
app: see [installation](installation.md). Local Spotify, downloads and the
adapter's backup now belong to the Spotify card app.

These changes run in the card adapter, Setup app and optional Encore server
image. They require no Q2 Pod firmware patch. The published q2-v0.1 archives
do not contain them; build this branch to test them.

## Output and timing

Pair the headphones in Q2's Bluetooth settings and select Bluetooth output.
Snapify follows `/tmp/q2-librespot.out`, the same output selection used by the
original Spotify app. Bluetooth uses Q2's existing `q2video -s` helper and its
44.1 kHz/S16 stereo input contract; it follows the firmware's volume messages,
Mono Audio and channel-swap handling. Output changes reopen the sink. Ordinary
volume changes do not restart playback. A Sony WH-1000XM4 listener confirmed
audio on the physical Q2. Other headsets and USB output need testing.

Bluetooth transmission uses the negotiated codec. A "24-bit · unaltered" label
describes the samples received, not what Bluetooth carries. Wired output plays
them as packed 24-bit PCM.

In Snapify → Settings → Snapcast connection → Playback preferences:

- **150 / 350 / 800 ms:** choose buffering for latency versus network tolerance.
  Balanced 350 ms is the default. These are client buffer targets, not measured
  end-to-end latency or a multiroom synchronization guarantee.
- **Preserve source bit depth / 16-bit output:** select wired PCM output depth.
  Changing output depth alone does not reduce network traffic.
- **No trim / -3 / -6 dB:** optional digital headroom. Default zero adds no
  volume filter. A trim changes samples and is not ReplayGain metadata support.
- **Extra sync delay:** adjust the displayed position by -1,000 to +3,000 ms.
  Positive values delay the UI further for headset latency.

The position estimate subtracts the client buffer, queued PCM and sink delay.
Wired ALSA delay is read where available. Bluetooth uses the firmware sink's
200 ms ALSA setting; codec and headset buffering remain unmeasured. Lyrics
that use the firmware's playback position follow this adjusted timeline.

The bounded queue reuses storage, paces chunks using stream timestamps and
reconnects if it falls behind. It does not play a long backlog after a stall.
Same-format track changes and identical codec headers retain the open PCM
sink. Stop, explicit Seek and skip commands flush it. No fade is applied:
adding one would alter samples and needs separate click testing.

## Backend and playlist behavior

Choose Local or Encore through Setup, or through Spotify's Settings → Playback
backend while a track is loaded. The resident adapter changes helpers and
releases the previous output without restarting Streaming Services. A running
track and position are transferred on a best-effort basis; this is not a
guarantee that every server preserves the full queue during a backend change.

**Automatic local fallback** is off by default. When enabled, selecting a
downloaded track or encountering an unavailable Encore connection switches to
the original local helper. Existing download management remains in that helper.
The app checks its downloaded-tracks interface; it does not assume an ordinary
encrypted Spotify cache entry is an offline download. If neither local playback
nor the network is available, playback can still fail. It stays in fallback
until Encore is explicitly selected again; this avoids bouncing between outputs.

With shuffle off, selecting a playlist or album's first track loads the context
directly in Soloist. A physical test confirmed the expected context and track.
Later track selection prepares the context and offset through the
unchanged local Spotify helper, with its audio discarded, then activates
official Soloist through Spotify Connect. Snapify checks that Soloist reports
the requested context, track and playing state. Unsupported transfer falls back
to the selected track with a message. The documented Soloist Play API has no
playlist-offset field, so Snapify does not send an invented one.

## Artwork and battery

Resized JPEGs are cached by image URL and size under `.snapify/cache/artwork`.
The persistent cache has a 50 MiB and 2,000-file limit; the temporary RAM-backed
cache is limited to 8 MiB and 90 images. Album covers can be reused across song
changes and restarts. Failed or invalid cached images are fetched again.

The network packet reader reuses its header and payload storage. Format
conversion runs in FFmpeg, not in Go. No speculative garbage-collector tuning
is applied. Encore metadata already arrives through WebSocket events, and
lyrics are requested on demand. There is no supported userspace screen-lock
signal in the tested firmware, so this branch does not claim new lock-based
polling suspension or read the firmware process's memory.

## Setup and recovery

**Set up with phone** starts a five-minute, one-use form on the Q2's Wi-Fi IP.
It accepts your Encore WebSocket, control token and an optional Snapcast address,
and shows a six-digit PIN so the [server script](server-setup.md) can send the
same values. Five wrong PINs end it. The token
is written through Vault and is never echoed in the page. The form rejects
cross-origin requests and oversized submissions. Use a trusted LAN: the local
HTTP form is not encrypted. Wi-Fi client isolation can prevent access.

**Run diagnostics** checks Vault availability, whether the Spotify app's login is
there, the received stream format, selected output and recent buffer/jitter statistics. Its JSON file is
`/tmp/q2-snapify-diagnostics.json`. No token, private endpoint, Spotify username
or track identifier is included. A header probe verifies stream format, not
original Spotify source quality or audible output.

## Optional lower-bandwidth server stream

This needs the earlier patched Encore image, which is no longer part of the
[server setup](server-setup.md); its files are at the git tag
`legacy-patched-server`. The stock-image setup has no 16-bit stream:
16-bit music already arrives unaltered in its 32-bit PCM.

The patched Encore image can run an additional 44.1 kHz/16-bit FLAC source on
port **1706**, alongside the primary 24-bit stream on 1704. To enable it, add
this under the Encore service in the Compose override, then rebuild/recreate
using the same Compose files and pinned base image as your existing setup:

```yaml
environment:
  SNAPIFY_16BIT_STREAM: "1"
```

In Encore Audio Outputs, enable **Snapify16**, keeping the normal Snapcast
output enabled. Set Snapify's **Optional 16-bit server** to your host's port
1706, then choose **Use 16-bit server stream** in Playback preferences. A Q2
Tailscale installation needs a separate per-host loopback forward to port
1706; use its actual local port in Setup. The primary 24-bit endpoint stays
available. Choose **Use primary stream** to return to it.

Only selecting a real 16-bit server stream reduces transmitted sample data.
Uncompressed PCM uses one third fewer bytes than 24-bit at the same rate;
FLAC bandwidth savings vary with the content. The optional endpoint is disabled
by default and is not required for Bluetooth playback.

## Validation boundaries

Host tests cover actual FFmpeg 24-bit preservation and Bluetooth PCM conversion,
buffer ownership/timing/cancellation, repeated codec headers, cache reuse and
eviction, QR-form security, backup tampering and installer/restore behavior.
Race detection and vet run before device builds. On the physical Q2, account,
playlists and liked-song browsing succeeded after correcting startup ownership;
duplicate startup left the running catalog socket and PID intact. Bluetooth
playback was confirmed by the listener. An active track switched Encore → Local
→ Encore with its position advancing from approximately 61 to 63 seconds.
Starting the first playlist track retained the reported context; a later-track
transfer fell back with the documented message. The optional 16-bit endpoint
returned a 44.1 kHz/16-bit FLAC header in an isolated server test. Forced adapter
termination stopped its catalog, decoder and Bluetooth sink; normal wired playback still opened
the DAC at S24_LE/44.1 kHz. Longer network-stall, sleep/reconnect, other headset
and multiroom testing remains important before a public stable release.
Automatic offline fallback and the phone form have not been tested end to end
on this Q2; fallback is disabled by default. The phone form's validation and
one-use behavior are covered by host tests.
