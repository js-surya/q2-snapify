# Manual server setup

This is what [the setup script](server-setup.md) does, step by step, for people
who keep their own Compose files or publish Encore through a reverse proxy or
Tailscale. The result is the same: Encore's stock image, sending 44.1 kHz,
32-bit PCM that reaches the Q2 unaltered.

Start from a working Encore install with Spotify paired, as in
[Encore's guide](https://github.com/applied-chaos/encore). The examples assume
the Compose service is named `encore` and your Compose file is
`docker-compose.yml`; use your own names.

## 1. Fix the audio graph at 44.1 kHz

Encore's PipeWire graph otherwise runs at 48 kHz and resamples Spotify's
44.1 kHz audio. In your Encore folder, create `snapify/30-snapify-clock.conf`:

```
context.properties = {
    default.clock.rate = 44100
    default.clock.allowed-rates = [ 44100 ]
}
```

and `snapify/soloist-sink.conf`, Encore's own Soloist sink with its rate set:

```
context.objects = [
    { factory = adapter
      args = {
          factory.name = support.null-audio-sink
          node.name = "soloist-sink"
          node.description = "Soloist Sink"
          media.class = Audio/Sink
          object.linger = true
          audio.rate = 44100
          audio.position = [ FL FR ]
          monitor.channel-volumes = true
      }
    }
]
```

Both are needed: setting only the clock left the sink at 48 kHz in testing.
Mount them with an override, `compose.snapify.yaml`:

```yaml
services:
  encore:
    volumes:
      - ./snapify/30-snapify-clock.conf:/etc/pipewire/pipewire.conf.d/30-snapify-clock.conf:ro
      - ./snapify/soloist-sink.conf:/etc/pipewire/pipewire.conf.d/10-soloist-sink.conf:ro
```

So that a plain `docker compose up -d` always includes it, add to `.env`:

```
COMPOSE_FILE=docker-compose.yml:compose.snapify.yaml
```

Or pass both files with `-f` every time. Running Compose without the override
recreates Encore at 48 kHz. The clock applies to every output on this server.

## 2. Encore settings

In Encore's web console:

- **Settings → Snapcast**: in the server template, replace the `{{stream}}`
  line (or your existing `source = pipewire://...` line) with

  ```ini
  source = pipewire://?name=Spotify&sampleformat=44100:32:2&codec=pcm&capture_sink=true&target=soloist-sink
  ```

  Keep the rest of the template. If your Snapcast stream has another name under
  **Settings → Audio Outputs**, use that name in place of `Spotify`.
- **Settings → Listener**: turn on **Public listener page**. Encore then
  forwards Snapcast's audio at `/stream` on its own port, which is where
  Snapify takes it from. This restarts Snapcast.

Use `codec=pcm` and 32 bits. Snapcast 0.35's PipeWire reader corrupts 24-bit
capture, and the Q2's FFmpeg can't decode 32-bit FLAC, so PCM is the format
that is both exact and playable. It is about 2.8 Mbit/s.

Then apply the override: `docker compose up -d`.

## 3. Turn off loudness normalization

Soloist normalizes loudness by default, which scales every sample. There is
no console switch for it. With Encore stopped, set it in Soloist's preferences:

```sh
docker compose stop encore
docker run --rm -v <project>_soloist-data:/data --entrypoint sh ghcr.io/applied-chaos/encore:latest -c '
  for p in /data/settings/Users/*-user/prefs; do
    cp -p "$p" "$p.before"
    grep -q "^audio.normalize_v2=" "$p" &&
      sed -i "s/^audio.normalize_v2=.*/audio.normalize_v2=false/" "$p" ||
      echo "audio.normalize_v2=false" >>"$p"
  done'
docker compose start encore
```

`<project>` is your Compose project name, usually the folder name
(`docker volume ls` lists it). The file exists only after Spotify pairing.

Spotify's volume needs nothing on the server: Snapify holds it at 100% and you
change volume on the Q2.

## 4. Check it

```sh
docker exec encore timeout 2 pw-metadata -n settings | grep clock.rate   # 44100
docker exec encore grep sampleformat /etc/snapserver.conf          # 44100:32:2 ... codec=pcm
curl -s -o /dev/null -w '%{http_code}\n' --max-time 3 \
  -H 'Connection: Upgrade' -H 'Upgrade: websocket' -H 'Sec-WebSocket-Version: 13' \
  -H 'Sec-WebSocket-Key: c25hcGlmeS1jaGVjay0xMg==' http://127.0.0.1:<port>/stream   # 101
```

`<port>` is the port of Encore's console (`proxy.listen` in `config.yaml`, 80 by
default). On the Q2, play a song: Playback preferences should show
"16-bit · unaltered" or "24-bit · unaltered".

## 5. Connect the Q2

In **Streaming → Snapify Setup**, set **Encore WebSocket** to your Encore
address (`ws://192.168.1.20:<port>` on a LAN, `wss://...` through HTTPS) and
**Encore control token** to `proxy.token` from `config.yaml` (also under
**Settings → Soloist**). Leave **Snapcast connection → Primary Snapcast server**
blank: Snapify then takes audio from the same address at `/stream`. Or run the
script with `--link` from a machine on the Q2's Wi-Fi.

## Through a reverse proxy or Tailscale

Encore's control (at `/`, with the token) and its audio (at `/stream`) share one
port, so a single HTTPS route carries both. Nothing else needs publishing: not
Snapcast's ports 1704, 1705 or 1780, and no mDNS service files.

**Keep that route private.** `/stream` needs no token while the Listener is on,
and Encore's `/listen` page comes with it: anyone who reaches the address can
listen. Publish it on your tailnet or LAN only. Never forward Encore's port to
the internet, and don't use Tailscale Funnel for it.

What a route needs:

- WebSocket upgrades passed through for every path.
- Long-lived connections: the audio stream stays open for hours.
- No response buffering on `/stream`.

**Tailscale.** `tailscale serve` proxies HTTPS to Encore's port and passes
WebSockets; a Tailscale Service does the same under its own name. See
Tailscale's documentation for both. For example:

```sh
tailscale serve --bg http://127.0.0.1:<port>
```

Encore can then listen on `127.0.0.1` only (`proxy.listen: 127.0.0.1:<port>`),
reachable just through Tailscale. Soloist's Spotify Connect pairing doesn't use
Encore's port. The test server ran this way, with a Tailscale Service as the
only route to Encore, and played for long sessions with control and audio both
on the one address.

**Caddy** proxies WebSockets by default: `reverse_proxy 127.0.0.1:<port>`.
**nginx** needs, in the `location`: `proxy_http_version 1.1;`,
`proxy_set_header Upgrade $http_upgrade;`,
`proxy_set_header Connection "upgrade";`, `proxy_buffering off;` and a long
`proxy_read_timeout`. The Caddy and nginx settings are standard WebSocket
proxying; they weren't tested with Snapify.

On the Q2, use `wss://encore.your-tailnet.ts.net` (your own name) as the Encore
WebSocket and leave the Snapcast server blank. A tailnet address needs the
[Q2 Tailscale](https://github.com/js-surya/q2-tailscale) card app. Its userspace
networking used about 40% of the Q2's CPU for this 2.8 Mbit/s stream, against
about 1% on the LAN, so it costs battery. At home, a LAN address is lighter.

To link a Q2 that isn't on the server's network, type the address and token in
Snapify Setup; see [linking from another network](server-setup.md#link-from-another-network).

## Undo

Remove `compose.snapify.yaml`, the `snapify/` folder and the `COMPOSE_FILE`
line, put back your Snapcast template line, turn off the Listener, and restore
`prefs.before` with Encore stopped. Then `docker compose up -d`.
