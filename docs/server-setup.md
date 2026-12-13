# Server setup

Snapify plays Spotify through your own [Encore](https://github.com/applied-chaos/encore)
server. One script sets that server up for unaltered audio and links your Q2.

- Works on a new or an existing Encore install.
- Uses Encore's stock image: nothing to build.
- Backs up what it changes, and `--undo` puts it all back.

Prefer to make the changes yourself, or run Encore behind your own reverse
proxy? See [manual setup](server-manual.md).

## Before you start

You need:

- **A 64-bit Linux machine** that stays on, such as a Raspberry Pi 4 or 5
  (arm64 or amd64). On a Mac or Windows PC, see [Mac or Windows](#mac-or-windows).
- **Docker**, with Docker Compose v2. See [Install Docker](#install-docker).
- **Spotify Premium** and your own **Soloist API key**
  ([how to get one](../README.md#get-a-soloist-api-key)).
- **Snapify on the Q2** ([installation](installation.md)), and the Q2 on the
  same Wi-Fi as the server for the last step. Not possible? See
  [link from another network](#link-from-another-network).

### Install Docker

Skip this if `docker compose version` already works on the server.

```sh
curl -fsSL https://get.docker.com | sh
```

This is Docker's own install script. It installs Docker and Docker Compose v2
and starts Docker. To use Docker without `sudo`, also run this, then log out
and back in:

```sh
sudo usermod -aG docker $USER
```

Without it the setup script still works: it uses `sudo` for its Docker
commands and may ask your password once.

If Docker is missing, the setup script shows the install command and stops
without changing anything.

### Mac or Windows

Encore runs on Linux only, and Docker on a Mac or Windows PC isn't enough. Docker
Desktop runs containers inside a hidden virtual machine, so your phone's
Spotify can't discover Encore on your network to pair with it.
[Encore's FAQ](https://github.com/applied-chaos/encore#faqs) says the same.

What works instead is a **Linux virtual machine with bridged networking**:

1. Install a VM app: UTM, Parallels or VirtualBox on a Mac, Hyper-V on Windows.
2. Create a 64-bit Linux VM, such as Ubuntu Server or Debian.
3. Set its network to **bridged** (in Hyper-V: an external virtual switch), so
   the VM gets its own address on your Wi-Fi. NAT or "shared" networking
   won't work: Spotify can't find Encore behind it.
4. Inside the VM, [install Docker](#install-docker) and run the script as
   below.

The computer has to stay awake whenever you listen: turn off sleep, or use a
Raspberry Pi, which is made for this. Some Wi-Fi networks block the discovery
traffic of bridged VMs; if pairing never finishes, try a wired connection.

This route is expected to work but hasn't been tested end to end. Windows 11's
WSL2 in mirrored networking mode may also work; it's untested too.

## Run the script

On the server, as your normal user (not root):

```sh
base=https://github.com/js-surya/q2-snapify/releases/latest/download
curl -fsSLO "$base/snapify-server.sh" -fsSLO "$base/snapify-server.sh.sha256"
sha256sum -c snapify-server.sh.sha256
bash snapify-server.sh
```

The third line checks the download: it must say `snapify-server.sh: OK`.

Or in one line, without that check:

```sh
bash <(curl -fsSL https://github.com/js-surya/q2-snapify/releases/latest/download/snapify-server.sh)
```

Running a script on your server is your decision: read it first if you can.

## The six steps

The script shows `Step N of 6` as it goes. Most steps need nothing from you.

| Step | What the script does | What you do |
|---|---|---|
| **1 · Encore** | Finds your Encore, or offers to install it in `~/encore` as in Encore's guide | Press Enter if it offers to install Encore |
| **2 · Console login and Soloist key** | On a new install, creates Encore's console login. Stores your Soloist key if Encore has none, and the name Spotify shows for the server | Choose a username and password. Paste the key; neither is shown as you type. Name the server, or press Enter for **Snapify** |
| **3 · Settings for unaltered audio** | Lists what it changes, backs up, restarts Encore with the new settings | Nothing |
| **4 · Pair with Spotify** | Waits until Spotify has used the server once, then turns off loudness normalization | On a phone on the same Wi-Fi: Spotify → devices icon → pick **Snapify**, or the name you chose → play anything |
| **5 · Checks** | Tests each setting on the running server and shows ✓ or ✗ | Nothing. On a ✗, see [Troubleshooting](#troubleshooting) |
| **6 · Link your Q2** | Sends the Encore address and control token to the Q2 | See below |

Steps that are already done, such as a login or pairing from an earlier run,
are skipped with a ✓.

### Step 6: link your Q2

1. On the Q2, open **Snapify → Settings → Set up from your phone**. It shows an
   address (like `192.168.1.50:8888`) and a six-digit PIN.
2. Type the address and the PIN into the script.
3. The script asks for the address the Q2 should use to reach Encore:
   - **At home:** press Enter to accept the suggestion.
   - **Through Tailscale or your own proxy:** type its address, such as
     `wss://encore.your-tailnet.ts.net`. If Encore listens on the server only,
     behind a proxy, the script says so and asks for that address.

The script says **Q2 linked**. The Q2 keeps the token in Q2 Vault if it's
installed, or on the card until you install Vault.

### Done

Play a song from **Snapify** on the Q2. Then open **Snapify → Settings →
Snapcast connection → Playback preferences**: **Receiving** shows
`16-bit · unaltered` or `24-bit · unaltered` for the playing track.

## Later: run again, link, undo

```sh
bash snapify-server.sh           # run again: safe, it skips what's done
bash snapify-server.sh --link    # link the Q2 again, or another Q2
bash snapify-server.sh --undo    # put back everything the script changed
```

Without the file, add the option to the one line, such as
`bash <(curl -fsSL https://github.com/js-surya/q2-snapify/releases/latest/download/snapify-server.sh) --undo`.

`--undo` leaves Encore itself installed. To remove an Encore the script
installed, with its settings, Soloist key and Spotify pairing (this can't be
undone): `cd ~/encore && docker compose down -v && cd ~ && rm -rf ~/encore`.

Run it again after an Encore update if the Q2 goes silent.

`--undo` restores your `config.yaml`, Spotify's preferences, your Compose files
and `.env`, starts Encore as it was, and deletes the script's backups (they
hold your Soloist key and control token). To stop the Q2 using this server,
clear the Encore address in **Snapify → Settings**, or use the Spotify app.

## Link from another network

The Q2's setup page answers on its own Wi-Fi address only, so step 6 needs the
server and the Q2 on the same network. If they aren't, steps 1 to 5 are still
done: give the Q2 the values yourself.

- **With a phone on the Q2's Wi-Fi:** open **Snapify → Settings → Set up from
  your phone** on the Q2, scan the code, and type the address and token into
  the form.
- **On the Q2:** in **Snapify → Settings**, set **Encore WebSocket**, then
  **Encore control token**.

The control token is `proxy.token` in Encore's `config.yaml`, also shown under
**Settings → Soloist** in Encore's console. It's not the console password or
the Soloist API key.

`--link` runs on the Encore server only, since it reads the token there.

## What it changes

Everything is in your Encore folder; your own Compose file isn't edited.

| Change | Why |
|---|---|
| `compose.snapify.yaml` and `snapify/` with two PipeWire files | Fix the audio graph at 44.1 kHz, Spotify's rate, so nothing is resampled |
| `COMPOSE_FILE` in `.env` | Encore's update steps (`docker compose pull && docker compose up -d`) keep the change |
| `config.yaml`: the Snapcast stream line | Snapcast sends 44.1 kHz, 32-bit PCM |
| `config.yaml`: `snapcast.listener: true` | Encore forwards the audio at `/stream` on its own port |
| `config.yaml`: Soloist API key, device name | Only if they weren't set |
| Spotify preferences: `audio.normalize_v2=false` | Loudness normalization changes every sample |

Backups: one `config/config.yaml.snapify-<time>` from before the first run,
`.snapify/` in your Encore folder, and `prefs.snapify-before` in Soloist's data.

Good to know:

- The 44.1 kHz clock applies to every output on this Encore server.
- You change volume on the Q2. Snapify holds Spotify's own volume at 100%; if a
  phone moves it, Snapify sets it back.
- Anyone who can reach Encore can listen to its stream. Keep it on your home
  network or Tailscale, and never forward its port to the internet.

## What "unaltered" means

Audio travels from Soloist to the Q2 as 44.1 kHz, 32-bit PCM, about
2.8 Mbit/s, which carries 16-bit and 24-bit music exactly. For each track,
Snapify checks the samples it receives:

| Q2 shows | Meaning |
|---|---|
| 16-bit · unaltered | Every sample fits 16 bits: what Soloist produced, unchanged |
| 24-bit · unaltered | Every sample fits 24 bits: what Soloist produced, unchanged |
| Altered · not bit-perfect | Something scaled the samples: volume below 100%, normalization, or a lossy source |

This shows nothing changed the audio between Soloist and the Q2. It can't
prove Spotify sent a lossless file: Spotify plays the lossy version of tracks
it has no lossless version of. Spotify Lossless is 16-bit or 24-bit at up to
44.1 kHz. Soloist's streaming quality was already Lossless on the test server
(`audio.play_bitrate_non_metered_enumeration=5` in its `prefs` file); the
script doesn't change it.

## Troubleshooting

| Symptom | What to do |
|---|---|
| "Encore runs on Linux only" | You're on a Mac or Windows: see [Mac or Windows](#mac-or-windows) |
| "Docker isn't installed" | [Install Docker](#install-docker), then run the script again |
| "Docker isn't running" | `sudo systemctl start docker` |
| "Port 80 is already in use" | Something else, often Pi-hole, uses port 80. Free it, or set Encore up on another port: [manual setup](server-manual.md) |
| "Can't write to …/encore" | `sudo chown -R $USER ~/encore`, then run the script again |
| A check shows ✗ | `cd ~/encore && docker compose logs --tail 50` |
| Pairing never finishes | The phone is on the same Wi-Fi, not a guest network |
| "Couldn't reach the Q2" | Same Wi-Fi, the setup page still open on the Q2 (it closes after 5 minutes), no client isolation. Or [link from another network](#link-from-another-network) |
| "Wrong PIN, or setup ended" | Open **Set up from your phone** again: five wrong PINs end it |
| Q2 shows "Altered" | Spotify's volume or normalization was changed from another device, or the track isn't lossless |
| Silence after an Encore update | Run the script again |
| You pressed Ctrl-C midway | Encore is started again for you. Run the script again, or `--undo` |

See [validation](24-bit-validation.md) for the measurements behind this setup.
