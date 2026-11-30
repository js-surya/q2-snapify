# Install Snapify on a Q2

This prerelease uses your own Encore server and Spotify account. It replaces
the Spotify launcher on your card and keeps the original player as its browsing
helper. It does not flash firmware. Read the limitations before installing.

**Spotify Premium is required for this setup.** Snapify does not implement a
PlayPlay DRM bypass. In Encore mode, playback and decryption are handled by
Spotify's official Soloist client; Snapify receives its audio through Encore
and Snapcast. This is an independent project, not endorsed by Spotify.

## Requirements

- Your own Spotify Premium account and Soloist API key.
- A Shanling Q2 running Q2 Pod with native Spotify browsing and card-app support.
  Physical testing was on development firmware; this release has not been
  freshly validated on stock 1.9.6 or other devices.
- The original Spotify card app installed, opened at least once, and signed in.
  Its `.spotify` directory must contain `librespot`, `run` and `aplay.sh`.
- [Q2 Vault](https://github.com/js-surya/q2-vault/releases) installed and working.
- Your own [Encore installation](https://github.com/applied-chaos/encore), paired
  with your Spotify account, with Snapcast enabled under Audio Outputs.
- Wired headphones, or Bluetooth headphones for the development branch. The
  q2-v0.1 release supports wired output only. USB output is unvalidated.
- A macOS/Linux POSIX shell to run the card installer, or shell access to the Q2
  with Streaming Services stopped. The commands below use macOS card paths;
  replace them with your actual mount path. Windows users need a POSIX shell
  with access to the mounted card; Windows installation is not separately tested.

## 1. Prepare your server

Complete Encore's normal setup and pair Soloist by selecting its device in
Spotify on the same LAN. Enable its Snapcast output. A valid Soloist API key
alone is not a Spotify login.

For the tested 24-bit configuration, follow the [server setup guide](lossless-audio.md).
It covers the patched Snapserver build, fixed 44.1 kHz graph and sink settings,
verification and rollback. Download the separate server setup ZIP from this
release and extract it beside your existing Encore Compose file.

A working 16-bit FLAC server can also feed Snapify. The known affected stock
Snapserver native PipeWire reader must not be changed to 24-bit without the
server fix. The Encore external-server feeder's defaults are 48 kHz/16-bit;
changing only a downstream server declaration cannot recover discarded bits.

## 2. Back up and extract the card package

Shut down the Q2 and mount its SD card on your computer. Keep a separate copy
of the existing `.spotify` directory before starting. Do not format the card
or remove its cache/session files.

Verify the downloaded ZIP against `SHA256SUMS` from the release. On macOS:

```sh
shasum -a 256 /path/to/q2-snapify-v0.1-COMMIT.zip
```

Extract the **card ZIP**, not the server ZIP, at the card root. The resulting
layout includes `.snapify/q2app`, `.snapify/q2-snapify`, `.snapify/install.sh`
and `.snapify/restore.sh`. Hidden folders can be shown in Finder with
Command-Shift-period.

Do not extract it as an extra parent folder such as `card/q2-snapify/.snapify`.
When updating, merge/replace individual package files in the existing `.snapify`
folder. Do not delete that folder, its `settings.json`, or its Spotify backup.

## 3. Install the native adapter

For a card mounted as `/Volumes/Q2`, run:

```sh
sh "/Volumes/Q2/.snapify/install.sh" "/Volumes/Q2"
```

Use your actual card name. Alternatively, from a Q2 shell after stopping
Streaming Services:

```sh
sh /mnt/mmc/.snapify/install.sh /mnt/mmc
```

The installer checks for Vault and an existing Spotify installation. On first
installation it saves `librespot`, `run` and `aplay.sh` in
`.snapify/spotify-backup`. It copies that original player to `.snapify/q2-catalog`
and installs Snapify's wrapper as `.spotify/run`. Existing backups are reused,
never replaced during normal updates. A missing or incomplete backup causes
installation to stop. Keep the backup for as long as the adapter is installed.

The original Spotify cache and login remain in `.spotify/cache`. The installer
does not select Encore until you configure it. It does not copy your original
player or credentials into any release archive.

Safely eject the card, put it in the Q2 and boot it.

## 4. Configure your connection

In Encore, open **Settings → Soloist**, and reveal/copy the **WebSocket auth
token**. Use the full control token (`proxy.token`), not the read-only listener
token. This is separate from the Soloist API key and your Encore web password.
See [Encore's control authentication](https://github.com/applied-chaos/encore/blob/main/site/advanced/websocket.md).

On the Q2, open **Library → Apps → Snapify Setup**:

1. Set **Encore WebSocket**, for example `ws://encore.local/` on a trusted LAN,
   or your own reachable `wss://` endpoint. Use the port where Encore's web
   console listens. Do not append `?token=...`; the token is entered separately.
2. Set **Encore control token**. Snapify stores it through Vault.
3. Open **Snapcast connection**, enter your server host and audio port (normally
   `encore.local:1704`), and choose **Test connection**. A successful test reports
   the received FLAC sample rate and bit depth.
4. Confirm the Encore status becomes **Connected**.
5. Under **Playback backend**, select **Encore / Soloist**.
6. Open **Streaming → Spotify**. On q2-v0.1, first stop Streaming Services.
   The development branch applies backend changes in place.

The development branch also has **Set up with phone**: scan its QR code on
the same trusted Wi-Fi and paste the three values into a one-use form. The
link expires after five minutes and the token goes directly to Q2 Vault.
Networks with client isolation may block it; manual entry remains available.
The local form uses HTTP, so use it only on a trusted network.

Use an IP address if your Q2 does not resolve `.local` names. All addresses in
this guide are examples, not working shared servers. Each user supplies their
own server, token, Spotify login and Soloist API key.

The Encore path reuses the original Spotify card session for browsing. You do
not need to enter a Spotify developer client ID or use Snapify's older Web API
sign-in prototype. That source remains in the repository but is not the setup
path for this release.

### Tailscale

Install [Q2 Tailscale](https://github.com/js-surya/q2-tailscale) and use your own
tailnet. Enable it on the Q2. Configure a per-host loopback forward to your
Encore host's Snapcast port 1704 and enter the actual local forward address in
Snapify, such as `127.0.0.1:21704` if that is the port you chose. The forward
must be configured first; that example port is not reserved or automatic.

The WebSocket control address is separate. Use your Encore HTTPS/WSS endpoint
or another working route through your tailnet. A successful WebSocket connection
does not prove the Snapcast port is reachable. Check both separately.

## 5. Test playback

Open a playlist in Spotify on the Q2 and select a song. Confirm audio, title,
artwork and controls. Leave the screen and lock the Q2 to check background
playback. If testing the 24-bit profile, also follow the server guide's running
rate and hardware-format checks.

If sound also comes from a computer, close its Snapweb/Encore browser audio
player. Snapcast can send the same stream to multiple clients. Pausing Spotify
itself pauses the shared source for all listeners.

## Update

Stop Streaming Services or shut down the device. Extract a newer card ZIP over
its existing package files, preserving `.snapify/settings.json`,
`.snapify/spotify-backup`, `.snapify/q2-catalog`, and Vault's data. Run the
installer again, then reopen Spotify. Existing Encore/backend settings remain.
The server image is updated separately using the server guide.

Do not use the Q2 App Store's Spotify **Update** or **Remove** while expecting
the adapter to remain installed: these can replace/delete `.spotify` files.
To update the original browsing helper, first restore Spotify, update and pair
the original app, then save a separate copy of the old backup before moving
`.snapify/spotify-backup` aside and reinstalling Snapify. Never discard the only
known-good original backup to recover from an incomplete installation.

## Switch back or uninstall

For temporary local playback, choose **Local Spotify** in Snapify Setup.
The development branch switches in place. On q2-v0.1, stop Streaming Services
and reopen Spotify. This keeps Snapify installed.

To restore the original Spotify files, shut down and mount the card, then run:

```sh
sh "/Volumes/Q2/.snapify/restore.sh" "/Volumes/Q2"
```

From a Q2 shell with Streaming Services stopped, use `/mnt/mmc` for both paths.
The restore script restores the original player, launcher and output script,
removes the adapter marker and selects local mode. Cache, Snapify settings,
original backups and the saved Vault token are preserved. The restored Spotify
app takes effect after reopening it or rebooting. Restoring does not stop an
already-running process.

If completely removing Snapify, stop its card app as well (or shut down), remove
its `.snapify` folder only after confirming the restoration, and remove its
saved credential through Vault if you no longer need it. Removing the card
folder alone does not delete the encrypted credential held by Vault.

## Troubleshooting

| Symptom | Check |
|---|---|
| Setup app missing | `.snapify/q2app` is directly below the card root and Vault is installed. |
| Vault/token error | Vault is running and the full Encore control token was saved. |
| Encore rejects the token | Use the WebSocket auth token, not the web password, API key or read-only token. |
| Cannot reach Encore | Check Q2 Wi-Fi, hostname/port, HTTPS/WSS endpoint and Tailscale route. |
| Connected but silent | Test the separate Snapcast audio address; ensure Snapcast is enabled and Soloist is paired/playing. |
| Browsing unavailable | Pair the original Spotify app first; check that the original browsing helper and backup exist. |
| Old backend still runs | On q2-v0.1, stop Streaming Services and reopen Spotify after changing modes. |
| Retry immediately after opening Spotify | Development builds wait for the catalog helper and guard duplicate launches. Retry once after installing an update; do not start the adapter manually as root. |
| Loud distorted 24-bit sound | Stop playback and verify the server patch. Do not use the affected stock 24-bit PipeWire source. |
| Sound from both Q2 and computer | Close the computer's browser audio player; it is a second Snapcast client. |

When reporting a problem, include firmware, Encore and Snapserver versions,
connection status and audio format. Redact tokens, login/session files,
`settings.json`, server configuration secrets and private addresses before
sharing logs or screenshots. Development builds provide **Maintenance → Run
diagnostics**, which writes a report without tokens, server addresses or track
identifiers to `/tmp/q2-snapify-diagnostics.json`. **Re-apply adapter** verifies
the original backup's checksum before reinstalling the wrapper. It does not
adopt an App Store update as a new original browsing helper automatically.
