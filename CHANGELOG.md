# Changelog

## q2-v0.6 — 2026-12-30

- Fixed: when Q2 Vault was installed but not running, Snapify asked to sign
  in to Spotify again and to save the Encore control token, though both were
  still sealed in Vault. It now says **Vault isn't running**, Settings →
  Server says the same, and Snapify connects once Vault starts. Vault didn't
  start on Q2 Pod with more than 64 card apps on the card: it lists no more,
  and Vault may be one it leaves out.

## q2-v0.5 — 2026-12-22

- **Browse without the Spotify card app.** With a free app you make on
  Spotify's site, Snapify lists and searches your library itself, through
  Spotify's Web API, and never uses librespot. Set it up from your phone in
  **Settings → Account**. See [your own Spotify app](docs/own-spotify-app.md),
  including what stays private and Spotify's limits.
- **Simpler Settings:** Account, Sound, Server and Version. Sound has a row per
  setting with its value, and each opens its choices. The shuffle and repeat
  page is called Playback.
- The phone setup pages have a new look and say what stays on the Q2.
- Fixed: the Q2 refused the Encore form when it was filled in on the phone's
  browser. Linking with the server script was not affected.
- Fixed: the code to scan could fail to show on the Q2 while the player's
  status was being written.

## q2-v0.4 — 2026-12-20

- Browsing and search keep working after Q2 Pod moves the Spotify app into
  the hidden `.q2/apps` folder (Spotify q2-v1.13 on Q2 Pod 2.0.6).

## q2-v0.3 — 2026-12-13

- Settings shows the installed **Version**, and the diagnostics report
  includes it.
- For 45 seconds after start, Settings shows "Connecting to Encore" instead
  of Wi-Fi or Tailscale DNS errors, which clear on their own at boot. Token
  and address problems still show at once.
- The app icon and the menu's row icons are mono: white on a neutral grey,
  so they read the same in dark and Light Mode.

## q2-v0.2 — 2026-12-13

For Q2 Pod 2.0.2 and later, where Spotify is a card app.

- Snapify is its own **Snapify** card app on Streaming, with the firmware's
  Now Playing, buttons and scrubbing. It no longer replaces Spotify's
  launcher: the installer, restore script and Spotify backup are gone.
- Browsing uses the Spotify card app's librespot, read-only, with a copy of
  its login. Downloads, offline and local playback stay the Spotify app's.
- Lossless audio: 44.1 kHz 32-bit PCM over Encore's `/stream` (or Snapcast),
  Spotify's volume held at 100%, and a per-track "16-bit · unaltered" /
  "24-bit · unaltered" check that ignores the fade at track changes. The
  headphone jack plays at 24-bit.
- `snapify-server.sh`: one command sets up a new or existing Encore on its
  stock image, pairs Spotify, checks the result and links the Q2 with a PIN;
  `--undo` puts everything back. Replaces the patched-server recipe.
- The Encore token is sealed in Q2 Vault, or kept on the card until Vault is
  installed and then moved in.
- Icons on the menu, Bluetooth and USB output, phone setup with a QR code.
- Settings shows **Not set** for the Encore control token when none is saved,
  instead of "Stored in Vault".
- Removed code left from earlier designs that no screen reached any more: the
  Spotify Web API sign-in and pages, the Local Spotify backend and its
  automatic fallback, and the second 16-bit server. Old settings for them are
  ignored.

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
