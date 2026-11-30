# Encore and Soloist audio setup

Snapify receives FLAC from a Snapserver. The server, PipeWire graph and Q2
output must agree on the sample rate. The tested target for this setup is
44,100 Hz, 24-bit, stereo, over wired headphones. Development Bluetooth output
is described in [the userspace notes](userspace-improvements.md). Bluetooth
uses the headset's negotiated codec and is outside the sample-preservation claim.

See [validation results](24-bit-validation.md) for the physical Q2 test,
sample comparison and the limits of what was verified.

This is a fixed 44.1 kHz profile. It does not automatically follow source rate
changes. A source at another rate will require resampling with this profile.

## What lossless means here

FLAC preserves the PCM samples fed into its encoder. It cannot restore bits
discarded by a 16-bit capture, undo resampling, or turn a lossy Spotify source
into a lossless one. A displayed `24 bit` is the stream format, not proof of
the original track's resolution.

Use your own Spotify Premium account and Soloist API key. Spotify documents
Soloist support for up to 24-bit/44.1 kHz lossless audio, but the current
documented CLI and WebSocket API do not expose a quality selector or delivered
codec indicator. This server profile does not force the Spotify source quality.
If your Spotify/Soloist version offers a lossless quality control, select it;
the setting expresses a preference and does not verify each track's codec.
Do not assume changing the phone's local streaming quality changes Soloist.
See [Soloist's supported features](https://github.com/spotify/soloist#features),
[CLI](https://developer.spotify.com/documentation/soloist/reference/command-line)
and [API](https://developer.spotify.com/documentation/soloist/reference/websocket-api).

For a sample-preservation test, turn off normalization, EQ, crossfade and
other processing, and use unity gain upstream. PipeWire can use float32
internally without inherently losing signed 24-bit integer precision, but
resampling and gain changes alter the samples. Control listening volume on
the Q2. Do not confuse sample preservation with full-volume listening.

## Why stock Encore needs attention

Encore's documented built-in stream defaults to 48 kHz/16-bit FLAC. Its
external Snapcast feeder is also fixed at 48 kHz/16-bit. Changing only the
external Snapserver's format does not change the feeder's real output.

Snapserver 0.35.0 also has a 24-bit format mismatch in its native PipeWire
reader. Snapcast expects 24 valid bits in the lower three bytes of a
four-byte word, but the reader requests PipeWire's packed three-byte format.
The included patch changes that request to `SPA_AUDIO_FORMAT_S24_32_LE`.

On the test Pi, parallel captures showed 0% clipped samples at 16-bit and
99.1% at 24-bit. Eight seconds of 24-bit capture decoded to about six seconds,
consistent with the mismatched sample sizes. The Q2 and Mac decoded the
same captured 24-bit FLAC to identical PCM, locating this corruption upstream
of the Q2 decoder. This patch is a local fix, not an upstream release.

References:

- [Encore Snapcast settings](https://github.com/applied-chaos/encore/blob/main/site/audio/snapcast.md)
- [Encore external Snapcast feeder](https://github.com/applied-chaos/encore/blob/main/site/audio/sending.md)
- [Snapcast sample layout](https://github.com/snapcast/snapcast/blob/develop/doc/player_setup.md)
- [Snapcast native PipeWire reader](https://github.com/snapcast/snapcast/blob/v0.35.0/server/streamreader/pipewire_stream.cpp)
- [PipeWire clock configuration](https://docs.pipewire.org/page_man_pipewire_conf_5.html)

## Encore Docker installation

First complete Encore's normal setup and Spotify pairing. These additions
preserve its existing config, login and cache volumes. No credentials belong
in the Dockerfile, Compose override, or this repository.

From your Encore Compose directory, copy this repository's `server/encore`
directory to `./snapify-server`. Copy `snapify-server/compose.snapify.yaml`
beside your existing Compose file. The override assumes the service is named
`encore`; change that key if yours has another name.

The separate server setup ZIP (`snapify-server-setup.zip` when built locally)
contains `snapify-server/` and the
Compose override in that layout already. Extract it into your Encore Compose
directory. It contains only the build recipe and documentation, not a prebuilt
image, configuration secrets or Soloist itself.

Build on the server. The Dockerfile supports the native architecture and
pins the Snapcast source commit and archive checksum. The final image keeps
Encore's existing runtime and replaces Snapserver plus the PipeWire clock and
null-sink configuration. Both the clock and sink format are set to 44,100 Hz.
The clock profile also affects other outputs sharing that graph.

```sh
docker compose -f compose.yaml -f compose.snapify.yaml build encore
```

Substitute your existing Compose filename if it differs. To keep an existing
Encore version, set `build.args.ENCORE_IMAGE` in the override to its image tag
or digest before building. The example's `latest` selects the locally available
or fetched base image; record the digest used when deploying.

In Encore, open **Settings → Snapcast**. In its server configuration template,
replace only `{{stream}}` (or your existing `source = pipewire://...` line) with:

```ini
source = pipewire://?name=Spotify&sampleformat=44100:24:2&codec=flac&capture_sink=true&target=soloist-sink
```

Keep the rest of the template, including HTTP settings. If your Snapcast stream
has another name under **Settings → Audio Outputs**, replace `Spotify` with
that exact name so Encore links its ports. Keep the Snapcast output enabled.
Save, then apply the new image. This briefly interrupts Encore playback.

```sh
docker compose -f compose.yaml -f compose.snapify.yaml up -d --no-deps encore
```

Always use both Compose files when updating or recreating the patched service.
A plain upstream image update can replace the fix. Rebuild the custom image
after deliberately changing its Encore base image.

## Q2 connection

In **Library → Apps → Snapify Setup**, enter your Encore control WebSocket
address, your own control token and the Snapcast audio address. The token is
stored through Vault. Select **Encore / Soloist** as the playback backend.
On q2-v0.1, stop Streaming Services and reopen Spotify after changing backends.
The development branch switches the resident adapter in place.

For LAN playback use your server's reachable address and audio port 1704.
For Tailscale, enable the Q2 Tailscale card app and configure a per-host
loopback forward to that server's port 1704. Enter the actual local forwarded
address in Snapify. The control connection and audio address are separate.
Keep raw Snapcast ports on a trusted LAN or VPN rather than publishing them
directly to the internet.

The adapter derives the decoder and ALSA input formats from the FLAC header.
For 24-bit it uses FFmpeg `pcm_s24le` and ALSA `S24_3LE`, both packed three-byte
formats. That is separate from the four-byte PCM layout Snapserver expects
before encoding FLAC. See [FFmpeg formats](https://ffmpeg.org/ffmpeg-formats.html).

## Verify while a song is playing

On the Encore host (replace the container name if needed):

```sh
docker exec encore snapserver --version
docker exec encore sha256sum -c /usr/local/share/snapify/snapserver.sha256
docker exec -e XDG_RUNTIME_DIR=/run/pipewire encore pw-top -b -n 2
docker exec -e XDG_RUNTIME_DIR=/run/pipewire encore timeout 2 pw-metadata -n settings
```

The version prints the upstream revision because Snapserver truncates that
field to eight characters. The image label `io.snapify.snapcast-patch` is
`pipewire-s24-32-v1`, and its checksum manifest verifies the installed binary.
During playback, `pw-dump` should report `S24_32LE` for the Snapcast capture.
The metadata dump is stopped after two seconds because `pw-metadata` otherwise monitors forever;
`timeout` exiting with 124 is expected. Check the running Soloist source,
`soloist-sink` driver and Snapcast node all operate at 44,100 Hz. A 44,100 Hz
source and capture around a 48,000 Hz sink still need investigation. Check
the sink's format rate as well as its driver clock; changing only the clock
left the sink format at 48,000 Hz on the test system.

On the Q2, inspect `/proc/asound/card0/pcm0p/sub0/hw_params` during playback.
Check the rate and actual hardware format. A 24-bit FLAC header alone does
not prove that ALSA or the hardware retained all 24 bits. A 32-bit hardware
container may legitimately carry 24 valid bits. Unexpected 16-bit hardware
output needs investigation.

The stronger transport check captures the same FLAC segment independently
on the server side and Q2, decodes both, aligns the PCM and compares samples.
That proves that segment's transport/decoder preservation. It does not by
itself prove Spotify's source encoding or the analogue DAC output.

## Standalone Soloist

The same corrected Snapserver binary can be used without Encore. Configure
Soloist to play into a dedicated PipeWire sink and configure that graph for
44,100 Hz. Add a Snapserver source targeting that sink, with
`sampleformat=44100:24:2` and `codec=flac`. Set the target to the actual sink
name. Use WirePlumber or `pw-link` to connect the sink monitor to Snapserver
and verify both stereo links.

See [Snapcast's PipeWire guide](https://github.com/snapcast/snapcast/blob/develop/doc/pipewire-stream.md)
for graph and source configuration. The Docker build's `snapserver-build`
stage produces `/src/bin/snapserver`; a native installation must supply its
runtime libraries. Do not copy an arm64 binary to an amd64 server.

This describes audio transport. The current Snapify control connection uses
Encore's authenticated WebSocket. A standalone Soloist control endpoint has
not been validated as a drop-in replacement for it.

## Rollback

Restore your saved Encore server template or change its source back to
`44100:16:2`. Recreate Encore from the original Compose file without the
override. That removes the patched binary and the image's clock drop-in while
retaining the existing config and login volumes.

```sh
docker compose -f compose.yaml up -d --no-deps --force-recreate encore
```

The original image's graph may return to 48 kHz, so verify rates again. Do not
leave a 24-bit native PipeWire source enabled on the affected stock binary.
The Docker build and configuration files contain no personal addresses,
Spotify credentials, control tokens, or saved sessions.
