# Changelog

## Unreleased

- Bluetooth audio through Q2's existing q2video sink, with firmware volume handling.
- Single-instance adapter startup and consistent card-app ownership; wait for
  the catalog helper before serving the initial Spotify browse request.
- Activate Soloist before Play when another Connect device owns playback.
- Configurable 150/350/800 ms buffering, bounded reusable packet storage,
  stale-audio reconnect, estimated position compensation and manual sync offset.
- Optional 16-bit output and -3/-6 dB headroom; unchanged defaults preserve
  wired source samples. Same-format codec headers keep the PCM sink open.
- In-place Local/Encore switching, optional local fallback and verified
  playlist-context transfer with an explicit selected-track fallback message.
- One-use QR setup form, checksummed backup recovery and redacted diagnostics.
- Persistent resized artwork cache, capped at 50 MiB/2,000 images.
- Optional separate 44.1 kHz/16-bit server endpoint on port 1706.

See `docs/userspace-improvements.md` for validation and remaining limits.

## q2-v0.1 — 2026-11-30

First public prerelease of Snapify for Q2 Pod.

- Encore playback through the native Spotify browsing and Now Playing screens.
- The original Spotify card session supplies browsing without a separate Web API login.
- Encore controls, artwork, metadata, queue and position over its authenticated WebSocket.
- Control token stored through Q2 Vault, with connection status and reconnect handling.
- FLAC audio for wired headphones, including the tested 44.1 kHz/24-bit profile.
- Local Spotify/Encore selection through Snapify Setup, applied after restarting Streaming Services.
- Card installer and restore scripts that preserve the original Spotify files and session.
- Optional Encore Docker recipe correcting Snapserver 0.35.0's PipeWire 24-bit sample layout,
  with a persistent 44.1 kHz graph and null sink, detailed setup and rollback.

Physical validation used a Shanling Q2 and Raspberry Pi 5. An aligned 7.967-second
24-bit stream segment matched exactly across independent Mac/Q2 captures and
device decoding. Spotify's original per-track codec was not independently verified.
Installer/restore tests run on temporary host filesystems; a fresh public-package
installation on stock firmware has not been validated.

Known limits include wired output only, manual Streaming Services restart for
backend switching, playlist-offset/context loss when selecting individual tracks,
and position leading audio by the buffer delay. Standalone Soloist control and
long-duration/multiroom synchronisation are not validated. See the README and setup guides.
