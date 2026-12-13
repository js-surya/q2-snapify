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

## 1. Your server

The server is set up separately, by one script: see [server setup](server-setup.md),
or [manual setup](server-manual.md) for your own Compose files, a reverse proxy
or Tailscale. Install the card package first: the script's last step links
the Q2.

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

The server script links the Q2 for you: on the Q2, open
**Streaming → Snapify Setup → Set up from your phone** and type the address and
PIN it shows into the script. A phone on the same Wi-Fi can also scan the code
there and fill in a one-use form. Both send the values straight to the Q2's
Vault, expire after five minutes, and use plain HTTP, so use them on a trusted
network only. Wi-Fi client isolation can block them.

To enter the values by hand, open **Streaming → Snapify Setup**:

1. Set **Encore WebSocket** to your Encore address: `ws://` and the server's
   address and console port on a LAN, or your own `wss://` address through
   HTTPS or Tailscale. Don't add `?token=...`.
2. Set **Encore control token** to the full control token: `proxy.token` in
   Encore's `config.yaml`, also under **Settings → Soloist** in Encore's console.
   It is not the read-only token, the console password or the Soloist API key.
   See [Encore's control authentication](https://github.com/applied-chaos/encore/blob/main/site/advanced/websocket.md).
3. Leave **Snapcast connection → Primary Snapcast server** blank. Snapify then
   takes audio from the same address at `/stream`.
4. Confirm the Encore status becomes **Connected**.
5. Under **Playback backend**, select **Encore / Soloist**.
6. Open **Streaming → Spotify**. On q2-v0.1, first stop Streaming Services.
   The development branch applies backend changes in place.

All addresses in these guides are examples. Each user supplies their own
server, token, Spotify login and Soloist API key.

The Encore path reuses the original Spotify card session for browsing. You do
not need a Spotify developer client ID or Snapify's older Web API sign-in
prototype, which remains in the repository but is not the setup path.

### Tailscale

With [Q2 Tailscale](https://github.com/js-surya/q2-tailscale) on the Q2, use your
Encore server's `wss://` tailnet address as the Encore WebSocket and leave the
Snapcast server blank: control and audio share that one address. No port
forwards are needed. See [manual setup](server-manual.md#through-a-reverse-proxy-or-tailscale)
for publishing Encore on your tailnet, and the battery cost of streaming over it.

## 5. Test playback

Open a playlist in Spotify on the Q2 and select a song. Confirm audio, title,
artwork and controls. Leave the screen and lock the Q2 to check background
playback. **Snapify Setup → Snapcast connection → Playback preferences →
Receiving** shows "16-bit · unaltered" or "24-bit · unaltered" when the samples
arrive as Soloist produced them.

If sound also comes from a computer, close its Snapweb/Encore browser audio
player. Snapcast can send the same stream to multiple clients. Pausing Spotify
itself pauses the shared source for all listeners.

## Update

Stop Streaming Services or shut down the device. Extract a newer card ZIP over
its existing package files, preserving `.snapify/settings.json`,
`.snapify/spotify-backup`, `.snapify/q2-catalog`, and Vault's data. Run the
installer again, then reopen Spotify. Existing Encore/backend settings remain.
The server is updated separately: Encore's own update steps keep Snapify's
settings.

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

## If Spotify refuses your account

Spotify refuses some accounts' audio to librespot, which the Q2's Spotify app
plays with ("Spotify refused this account"). It's on Spotify's side; nothing on
the Q2 can change it, and Snapify doesn't try to get around it.

With Encore, such an account can still work, as Encore plays through Spotify's
own client (Soloist) with its own sign-in. This hasn't been tested with a
refused account yet.

- **Should work:** browsing on the Q2 (Spotify refuses the audio, not your
  library), and playback and controls through Encore.
- **Won't work:** Local Spotify, its downloads, and the automatic local
  fallback.
- If browsing on the Q2 fails too, choose songs in Spotify on your phone and
  play them to your Encore server: the Q2 still shows Now Playing and controls.

When Local Spotify is refused, Snapify notices, turns the automatic fallback
off and switches to Encore if it's set up. **Snapify Setup → Playback backend**
then says so, with **Check Local Spotify again** for when your account or
Spotify changes.

## Troubleshooting

| Symptom | Check |
|---|---|
| Setup app missing | `.snapify/q2app` is directly below the card root and Vault is installed. |
| Vault/token error | Vault is running and the full Encore control token was saved. |
| Encore rejects the token | Use the WebSocket auth token, not the web password, API key or read-only token. |
| Cannot reach Encore | Check Q2 Wi-Fi, hostname/port, HTTPS/WSS endpoint and Tailscale route. |
| Connected but silent | Encore's Listener is on (the server script turns it on); Soloist is paired and playing; the Snapcast server field is blank or correct. |
| Browsing unavailable | Pair the original Spotify app first; check that the original browsing helper and backup exist. |
| Old backend still runs | On q2-v0.1, stop Streaming Services and reopen Spotify after changing modes. |
| Retry immediately after opening Spotify | Development builds wait for the catalog helper and guard duplicate launches. Retry once after installing an update; do not start the adapter manually as root. |
| Loud distorted sound | Stop playback. The Snapcast template must use `sampleformat=44100:32:2&codec=pcm`, not a 24-bit format: Snapcast 0.35 corrupts 24-bit PipeWire capture. |
| "Spotify refused local playback" | See [If Spotify refuses your account](#if-spotify-refuses-your-account). |
| Receiving says "Altered" | Spotify's volume or normalization was changed, or the track has no lossless version. See [what "unaltered" means](server-setup.md#what-unaltered-means). |
| Sound from both Q2 and computer | Close the computer's browser audio player; it is a second Snapcast client. |

When reporting a problem, include firmware and Encore versions,
connection status and audio format. Redact tokens, login/session files,
`settings.json`, server configuration secrets and private addresses before
sharing logs or screenshots. Development builds provide **Maintenance → Run
diagnostics**, which writes a report without tokens, server addresses or track
identifiers to `/tmp/q2-snapify-diagnostics.json`. **Re-apply adapter** verifies
the original backup's checksum before reinstalling the wrapper. It does not
adopt an App Store update as a new original browsing helper automatically.
