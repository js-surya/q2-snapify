# Changelog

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
