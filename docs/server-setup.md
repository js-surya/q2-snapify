# Server setup

Snapify plays Spotify through your own [Encore](https://github.com/applied-chaos/encore)
server. One script sets that server up for unaltered audio and links your Q2.
It works on a new or an existing Encore install, uses Encore's stock image, and
can be undone.

Prefer to make the changes yourself, or publish Encore through a reverse proxy
or Tailscale? See [manual setup](server-manual.md).

## What you need

- A 64-bit Linux machine (arm64 or amd64), such as a Raspberry Pi 4 or 5, with
  Docker and Docker Compose v2. The script tells you how to install Docker if
  it's missing.
- Spotify Premium and a Soloist API key: see
  [how to get one](../README.md#get-a-soloist-api-key).
- The Q2 with Snapify installed ([installation](installation.md)), on the same
  Wi-Fi as the server for the linking step. See
  [linking from another network](#link-from-another-network) if it isn't.

## Run the script

The script is a release asset. Download it with its checksum, check it, then
run it. Replace `vX.Y` with the release you're installing:

```sh
base=https://github.com/js-surya/q2-snapify/releases/download/vX.Y
curl -fsSLO "$base/snapify-server.sh" -fsSLO "$base/snapify-server.sh.sha256"
sha256sum -c snapify-server.sh.sha256
bash snapify-server.sh
```

Running a script on your server is your decision: read it first if you can.
It backs up what it changes and `--undo` puts it back, but you are responsible
for your server.

Run it as your normal user. If Docker needs `sudo`, the script uses it for its
Docker commands only.

The script works in six steps and says what it's doing at each:

1. **Encore.** It finds your Encore install, or installs Encore in `~/encore`
   with the Compose file from Encore's guide.
2. **Console login and Soloist key.** On a new install it asks for a login for
   Encore's web console. It asks for the Soloist API key if none is set. Neither
   is shown as you type.
3. **Settings for unaltered audio.** It lists what it sets, then applies it.
4. **Pair with Spotify.** On a phone or computer on the same Wi-Fi, open
   Spotify, tap the devices icon and choose your server's name. The script
   waits for the pairing, then turns off loudness normalization.
5. **Checks.** It confirms each setting on the running server.
6. **Link your Q2.** On the Q2, open **Snapify → Settings → Set up from your
   phone**. It shows an address and a six-digit PIN. Type both into the
   script, and the address the Q2 should use for this server. The script sends
   the Encore address and control token straight to the Q2, which seals the
   token in Vault if it's installed.

Then play a song on the Q2. **Snapify → Settings → Snapcast connection → Playback
preferences → Receiving** shows what reached the Q2 for the current track.

## What it changes

All in your Encore folder, with your own Compose file left as it is:

| Change | Why |
|---|---|
| `compose.snapify.yaml` and `snapify/` with two PipeWire files | Fix the audio graph at 44.1 kHz, Spotify's rate, so nothing is resampled |
| `COMPOSE_FILE` in `.env` | Encore's update steps (`docker compose pull && docker compose up -d`) keep the override |
| `config.yaml`: the Snapcast template's stream line | Snapcast sends 44.1 kHz, 32-bit PCM |
| `config.yaml`: `snapcast.listener: true` | Encore forwards Snapcast's audio at `/stream` on its own port |
| `config.yaml`: Soloist API key, device name | Only if they weren't set |
| Spotify preferences: `audio.normalize_v2=false` | Loudness normalization changes every sample |

Backups go next to the originals: `config/config.yaml.snapify-<time>`,
`.snapify/` in your Encore folder, and `prefs.snapify-before` in Soloist's data.

Spotify's volume is held at 100% by Snapify on the Q2, not by the server: you
change volume on the Q2. A phone can still move it; Snapify sets it back.

The 44.1 kHz clock applies to every output on this Encore server.

## Link another Q2, or undo

```sh
bash snapify-server.sh --link   # link a Q2 again, or another one
bash snapify-server.sh --undo   # put back everything the script changed
```

`--undo` restores `config.yaml`, Spotify's preferences, any earlier
`compose.snapify.yaml` and `.env`, then starts Encore with the Compose files it
used before. To stop the Q2 using this server, clear the Encore address in
**Snapify → Settings**, or use the Spotify app instead.

## Link from another network

The Q2's setup page listens on its Wi-Fi address only, so the script must reach
the Q2 directly. If the server and Q2 are on different networks:

- Type the address and token on the Q2 in **Snapify → Settings**
  (Encore WebSocket, then Encore control token), or
- On a phone on the Q2's Wi-Fi, open **Snapify → Settings → Set up from your
  phone**, scan the code and type the address and token in the form.

`--link` runs on the Encore server only: it reads the token from Encore there.

The control token is `proxy.token` in Encore's `config.yaml`, also shown under
**Settings → Soloist** in Encore's console. It is not the console password or
the Soloist API key.

## What "unaltered" means

Audio travels from Soloist through Snapcast to the Q2 as 44.1 kHz, 32-bit PCM,
about 2.8 Mbit/s. That container carries 16-bit and 24-bit music exactly.

For each track, Snapify checks the samples it receives:

| Q2 shows | Meaning |
|---|---|
| 16-bit · unaltered | Every sample fits 16 bits: what Soloist produced, unchanged |
| 24-bit · unaltered | Every sample fits 24 bits: what Soloist produced, unchanged |
| Altered · not bit-perfect | Something scaled the samples: volume below 100%, normalization, or a lossy source |

This shows the audio wasn't changed on the way from Soloist to the Q2. It
doesn't prove that Spotify delivered a lossless file: Spotify plays the lossy
version of tracks it has no lossless version of, and gives no way to check.
Spotify Lossless is 16-bit or 24-bit at up to 44.1 kHz. On the test server,
Soloist's streaming-quality preference was already Lossless
(`audio.play_bitrate_non_metered_enumeration=5` in its `prefs` file); the
script doesn't change it.

## Troubleshooting

| Symptom | Check |
|---|---|
| A check fails | `cd ~/encore && docker compose logs --tail 50` |
| Pairing never finishes | The phone is on the same Wi-Fi, not a guest network; Encore uses host networking |
| "Couldn't reach the Q2" | Same Wi-Fi, the Q2's setup page still open (it closes after 5 minutes), no client isolation |
| "Wrong PIN, or setup ended" | Start **Set up from your phone** again: five wrong PINs end it |
| Q2 shows "Altered" | Spotify's volume or normalization was changed from another device, or the track isn't lossless |
| Silence after an Encore update | Run the script again: it is safe to repeat |

See [validation](24-bit-validation.md) for the measurements behind this setup.
