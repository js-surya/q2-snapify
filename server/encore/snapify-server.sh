#!/usr/bin/env bash
# Snapify server setup: makes an Encore server send Spotify unaltered to a Q2.
#
#   bash snapify-server.sh          set up (new or existing Encore), then link a Q2
#   bash snapify-server.sh --link   link another Q2 only
#   bash snapify-server.sh --undo   put back the settings it changed
#
# It runs everything it needs inside Encore's own image: no other tools to install.
# Secrets (the Soloist key, the console password, the control token) never go on
# a command line, and are never printed.
set -Eeuo pipefail # -E: the ERR trap that restarts a stopped Encore reaches into functions

ENCORE_IMAGE=ghcr.io/applied-chaos/encore:latest
# How to run this script again, for its messages: run as a file, that file;
# run straight from the download (bash <(curl …)), the same one line.
case $0 in
/dev/fd/* | /proc/*) ME="bash <(curl -fsSL https://github.com/js-surya/q2-snapify/releases/latest/download/snapify-server.sh)" ;;
*) ME="bash $0" ;;
esac
STAMP=$(date +%Y%m%d-%H%M%S)

bold=$'\e[1m' dim=$'\e[2m' green=$'\e[32m' red=$'\e[31m' off=$'\e[0m'
[ -t 1 ] || bold= dim= green= red= off=
STEP=0
step() { STEP=$((STEP + 1)); printf '\n%sStep %d of 6 · %s%s\n' "$bold" "$STEP" "$1" "$off"; }
say() { printf '  %s\n' "$*"; }
ok() { printf '  %s✓%s %s\n' "$green" "$off" "$*"; }
bad() { printf '  %s✗%s %s\n' "$red" "$off" "$*"; }
die() { printf '\n%s%s%s\n' "$red" "$*" "$off" >&2; exit 1; }
# Answers come from the terminal, even when this script itself was piped in.
if { exec 3</dev/tty; } 2>/dev/null; then :; else exec 3<&0; fi
ask() { # ask VAR "question" [default]
	local reply
	read -r -u 3 -p "  $2${3:+ [$3]}: " reply || true
	printf -v "$1" '%s' "${reply:-${3:-}}"
}
ask_secret() {
	local reply
	read -r -u 3 -s -p "  $2: " reply || true
	echo
	printf -v "$1" '%s' "$reply"
}
wait_for() { # wait_for "what" seconds command...
	local what=$1 end=$((SECONDS + $2)) spin='|/-\' i=0
	shift 2
	until "$@" >/dev/null 2>&1; do
		i=$((i + 1))
		[ "$SECONDS" -lt "$end" ] || { printf '\r%*s\r' 70 ''; return 1; }
		printf '\r  %s %s' "${spin:i%4:1}" "$what"
		sleep 1
	done
	printf '\r%*s\r' 70 ''
}

# --- Docker -------------------------------------------------------------------

DOCKER=(docker)
find_docker() {
	[ "$(uname -s)" = Linux ] || die "Encore runs on Linux only. On macOS and Windows, Docker runs in a hidden VM, and Spotify can't find Encore on your network to pair. Run this in a Linux VM with bridged networking instead: https://github.com/js-surya/q2-snapify/blob/main/docs/server-setup.md#mac-or-windows"
	command -v curl >/dev/null || die "curl is needed. Install it (on Debian or Raspberry Pi OS: sudo apt install curl), then run this again."
	command -v docker >/dev/null || {
		say "Docker isn't installed. Install it with Docker's own script, then run this again:"
		say "  curl -fsSL https://get.docker.com | sh"
		exit 1
	}
	if ! docker info >/dev/null 2>&1; then
		sudo -n true 2>/dev/null || say "Docker needs sudo here. Your password may be asked once."
		DOCKER=(sudo docker)
		"${DOCKER[@]}" info >/dev/null 2>&1 || die "Docker isn't running. Start it, then run this again."
	fi
	"${DOCKER[@]}" compose version >/dev/null 2>&1 || die "Docker Compose v2 is needed (the 'docker compose' command)."
	case $(uname -m) in aarch64 | arm64 | x86_64 | amd64) ;; *) die "Encore needs a 64-bit system (arm64 or amd64)." ;; esac
}

# Node, in Encore's image, with its YAML library and the config folder.
encnode() { # encnode SCRIPT [docker -e NAME ...]
	local js=$1
	shift
	printf '%s' "$js" | "${DOCKER[@]}" run --rm -i --network host "$@" -v "$CFGDIR:/config" \
		--entrypoint node "$IMAGE" -
}

JS_HEAD='const fs=require("fs"),Y=require("/app/node_modules/yaml");
const P="/config/config.yaml",d=Y.parseDocument(fs.readFileSync(P,"utf8"));const g=k=>d.getIn(k.split("."));'

# --- Find Encore ----------------------------------------------------------------

DIR= SERVICE= CFGDIR= DATAVOL= IMAGE= BASEFILES= ALLFILES= PORT= LOCAL_ONLY=0
find_encore() {
	local id
	# A running Encore first; then a stopped one, which is started below.
	id=$("${DOCKER[@]}" ps -q --filter label=com.docker.compose.service=encore | head -1)
	[ -n "$id" ] || id=$("${DOCKER[@]}" ps -q --filter ancestor=$ENCORE_IMAGE | head -1)
	[ -n "$id" ] || id=$("${DOCKER[@]}" ps -aq --filter label=com.docker.compose.service=encore | head -1)
	[ -n "$id" ] || id=$("${DOCKER[@]}" ps -aq --filter ancestor=$ENCORE_IMAGE | head -1)
	[ -n "$id" ] || return 1
	local f='{{index .Config.Labels "com.docker.compose.project.working_dir"}}|{{index .Config.Labels "com.docker.compose.service"}}|{{index .Config.Labels "com.docker.compose.project.config_files"}}|{{.Config.Image}}'
	IFS='|' read -r DIR SERVICE BASEFILES IMAGE < <("${DOCKER[@]}" inspect -f "$f" "$id")
	[ -n "$DIR" ] || die "Encore runs here without Docker Compose. Snapify's setup needs the Compose install from Encore's guide."
	CFGDIR=$("${DOCKER[@]}" inspect -f '{{range .Mounts}}{{if eq .Destination "/config"}}{{.Source}}{{end}}{{end}}' "$id")
	DATAVOL=$("${DOCKER[@]}" inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}' "$id")
	[ -n "$CFGDIR" ] && [ -n "$DATAVOL" ] || die "Couldn't find Encore's config folder and data volume."
	# The Compose files Encore runs with now, and the user's own without Snapify's.
	ALLFILES=$(printf '%s' "$BASEFILES" | tr ',' '\n' | xargs -n1 basename | paste -sd: -)
	BASEFILES=$(printf '%s' "$ALLFILES" | tr ':' '\n' | grep -vx 'compose.snapify.yaml' | paste -sd: -)
	if [ -z "$(running_id)" ]; then
		say "Encore is stopped. Starting it."
		compose up -d >/dev/null 2>&1 || die "Encore didn't start. See: cd $DIR && docker compose logs"
		wait_for "Starting Encore" 120 running_id || die "Encore didn't start. See: cd $DIR && docker compose logs"
	fi
}

fresh_install() {
	DIR=$HOME/encore
	say "No Encore server found on this machine."
	say "If Encore runs here under another name, stop now (Ctrl-C) and see the manual setup guide."
	local yes
	ask yes "Install Encore in $DIR, as in Encore's guide? (y/n)" "y"
	case $yes in [yY]*) ;; *) die "Nothing changed." ;; esac
	if (exec 9<>/dev/tcp/127.0.0.1/80) 2>/dev/null; then
		die "Port 80 is already in use here (Pi-hole or a web server?). Encore's own guide uses port 80: free it, or install Encore on another port by hand (see the manual setup guide)."
	fi
	mkdir -p "$DIR"
	[ ! -e "$DIR/docker-compose.yml" ] || die "$DIR/docker-compose.yml exists but isn't running. Start it with 'docker compose up -d' there, then run this again."
	cat >"$DIR/docker-compose.yml" <<'EOF'
services:
  encore:
    image: ghcr.io/applied-chaos/encore:latest
    network_mode: host
    restart: unless-stopped
    cap_add:
      - SYS_NICE
    ulimits:
      rtprio: 95
    devices:
      - /dev/snd:/dev/snd
    volumes:
      - /run/udev:/run/udev:ro
      - /run/dbus:/run/dbus:ro
      - ./config:/config
      - soloist-data:/data
      - soloist-cache:/cache

volumes:
  soloist-data:
  soloist-cache:
EOF
	(cd "$DIR" && "${DOCKER[@]}" compose up -d) || die "Encore didn't start."
	wait_for "Starting Encore (the first start downloads Soloist)" 300 find_encore || die "Encore didn't start. See: cd $DIR && docker compose logs"
	ok "Encore installed in $DIR"
}

encore_port() {
	local env listen
	env=$("${DOCKER[@]}" inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$(running_id)" | sed -n 's/^ENCORE_PORT=//p')
	listen=$(encnode "$JS_HEAD"'process.stdout.write(String(g("proxy.listen")||"0.0.0.0:80"))')
	PORT=${env:-${listen##*:}}
	# Encore bound to this machine alone sits behind a proxy (Tailscale Serve, a web
	# server): the Q2 reaches it at the proxy's address, not this machine's.
	case ${listen%:*} in 127.* | localhost | "[::1]") [ -n "$env" ] || LOCAL_ONLY=1 ;; esac
}
running_id() { "${DOCKER[@]}" ps -q --filter label=com.docker.compose.service="$SERVICE" --filter label=com.docker.compose.project.working_dir="$DIR" | head -1; }
encore_up() { [ "$(curl -s -o /dev/null -w '%{http_code}' --max-time 2 "http://127.0.0.1:$PORT/")" != 000 ]; }
# Snapify's steps run Node in Encore's image: check it has what they use.
image_works() { encnode 'require("/app/node_modules/yaml");process.exit(typeof fetch=="function"&&typeof WebSocket=="function"?0:1)' >/dev/null 2>&1; }
config_ready() { encnode "$JS_HEAD"'process.exit(g("proxy.token")?0:1)'; }
compose() { (cd "$DIR" && "${DOCKER[@]}" compose "$@"); }

# --- Settings -------------------------------------------------------------------

write_override() {
	mkdir -p "$DIR/snapify" "$DIR/.snapify"
	[ -e "$DIR/.snapify/compose-files.before" ] || printf '%s\n' "$ALLFILES" >"$DIR/.snapify/compose-files.before"
	if [ -e "$DIR/compose.snapify.yaml" ] && ! grep -q 'Written by snapify-server.sh' "$DIR/compose.snapify.yaml"; then
		cp -p "$DIR/compose.snapify.yaml" "$DIR/.snapify/compose.snapify.yaml.before"
	fi
	cat >"$DIR/snapify/30-snapify-clock.conf" <<'EOF'
# Spotify plays at 44.1 kHz: run the audio graph there, so nothing is resampled.
context.properties = {
    default.clock.rate = 44100
    default.clock.allowed-rates = [ 44100 ]
}
EOF
	cat >"$DIR/snapify/soloist-sink.conf" <<'EOF'
# Encore's Soloist sink, fixed at 44.1 kHz to match the graph.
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
EOF
	cat >"$DIR/compose.snapify.yaml" <<EOF
# Written by snapify-server.sh. Undo: bash snapify-server.sh --undo
services:
  $SERVICE:
    volumes:
      - ./snapify/30-snapify-clock.conf:/etc/pipewire/pipewire.conf.d/30-snapify-clock.conf:ro
      - ./snapify/soloist-sink.conf:/etc/pipewire/pipewire.conf.d/10-soloist-sink.conf:ro
EOF
	# Encore's own update steps (docker compose pull && up -d) keep this file.
	# The user's own .env, once: a later run finds Snapify's, and keeps the first answer.
	if [ ! -e "$DIR/.snapify/env.before" ] && [ ! -e "$DIR/.snapify/env.none" ]; then
		if [ -e "$DIR/.env" ]; then cp -p "$DIR/.env" "$DIR/.snapify/env.before"; else : >"$DIR/.snapify/env.none"; fi
	fi
	{ grep -v '^COMPOSE_FILE=' "$DIR/.env" 2>/dev/null || true; echo "COMPOSE_FILE=$BASEFILES:compose.snapify.yaml"; } >"$DIR/.env.new"
	mv "$DIR/.env.new" "$DIR/.env"
}

# Edit config.yaml with Encore stopped, through Encore's own YAML library.
JS_CONFIG='const e=process.env;
if(e.SOLOIST_KEY)d.setIn(["soloist","api_key"],e.SOLOIST_KEY);
if(!g("soloist.device_name"))d.setIn(["soloist","device_name"],e.DEVICE_NAME||"Snapify");
d.setIn(["snapcast","listener"],true);
const name=g("snapcast.stream_name")||"Spotify";
let t=String(g("snapcast.server_config")||"[stream]\n{{stream}}\n\n[http]\nenabled = {{snapweb}}\nbind_to_address = {{bind}}\nport = 1780\ndoc_root = /usr/share/snapserver/snapweb\n");
const line=/^[ \t]*(\{\{stream\}\}|source[ \t]*=[ \t]*pipewire:\/\/\?[^\n]*target=soloist-sink[^\n]*)[ \t]*$/m;
if(!line.test(t)){console.error("Your Snapcast template has a custom stream line. Set it to sampleformat=44100:32:2&codec=pcm yourself.");process.exit(3)}
d.setIn(["snapcast","server_config"],t.replace(line,"source = pipewire://?name="+name+"&sampleformat=44100:32:2&codec=pcm&capture_sink=true&target=soloist-sink"));
fs.writeFileSync(P,d.toString());'

prefs_path() { "${DOCKER[@]}" run --rm -v "$DATAVOL:/data" --entrypoint sh "$IMAGE" -c 'ls /data/settings/Users/*-user/prefs 2>/dev/null | head -1' | grep -q prefs; }
set_normalization_off() {
	"${DOCKER[@]}" run --rm -v "$DATAVOL:/data" --entrypoint sh "$IMAGE" -c '
		for p in /data/settings/Users/*-user/prefs; do
			[ -e "$p.snapify-before" ] || cp -p "$p" "$p.snapify-before"
			if grep -q "^audio.normalize_v2=" "$p"; then sed -i "s/^audio.normalize_v2=.*/audio.normalize_v2=false/" "$p"
			else echo "audio.normalize_v2=false" >>"$p"; fi
		done'
}
normalization_off() { "${DOCKER[@]}" run --rm -v "$DATAVOL:/data" --entrypoint sh "$IMAGE" -c 'grep -qx "audio.normalize_v2=false" /data/settings/Users/*-user/prefs'; }

# --- Linking a Q2 ---------------------------------------------------------------

lan_ip() { ip route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -1; }

link_q2() {
	local q2 pin addr suggest
	suggest="ws://$(lan_ip)$([ "$PORT" = 80 ] || echo ":$PORT")"
	# Behind a proxy there's nothing to suggest: only its address works.
	[ "$LOCAL_ONLY" = 0 ] || suggest=
	say "On the Q2: Snapify → Settings → Set up from your phone."
	say "It shows an address and a PIN."
	ask q2 "Q2 address shown (like 192.168.1.50:8888)"
	ask pin "PIN"
	pin=${pin// /}
	if [ "$LOCAL_ONLY" = 0 ]; then
		say "The address the Q2 uses to reach this server. Press Enter for this home network,"
		say "or type your own, such as a wss:// Tailscale or HTTPS address."
	else
		say "Encore listens on this machine only, behind a proxy: type the proxy's address"
		say "the Q2 uses, such as wss://encore.your-tailnet.ts.net."
	fi
	ask addr "Encore address for the Q2" "$suggest"
	[ -n "$addr" ] || die "The Q2 needs Encore's address."
	[[ $addr =~ ^wss?://[^[:space:]/]+(:[0-9]+)?/?$ ]] || die "Use the form ws://host:port or wss://host."
	[[ $q2 =~ ^[0-9.]+(:[0-9]+)?$ ]] || die "That doesn't look like the Q2's address."
	[[ $pin =~ ^[0-9]{6}$ ]] || die "The PIN is six digits."
	[[ $q2 == *:* ]] || q2=$q2:8888
	# Node sends the token straight from config.yaml: it never reaches this shell.
	if Q2="$q2" PIN="$pin" ADDR="$addr" encnode "$JS_HEAD"'
		const body=new URLSearchParams({encore:process.env.ADDR,token:String(g("proxy.token"))});
		fetch("http://"+process.env.Q2+"/setup/"+process.env.PIN,{method:"POST",body,signal:AbortSignal.timeout(8000)})
		.then(async r=>{const t=(await r.text()).trim();if(!r.ok){console.error(r.status==404?"Wrong PIN, or setup ended on the Q2.":t);process.exit(1)}})
		.catch(()=>{console.error("Couldn'"'"'t reach the Q2. Is it on the same Wi-Fi, with the setup page open?");process.exit(1)})' \
		-e Q2 -e PIN -e ADDR; then
		ok "Q2 linked. Snapify on the Q2 now plays from this server."
	else
		bad "The Q2 wasn't linked. Run: $ME --link"
		return 1
	fi
}

# --- Checks ---------------------------------------------------------------------

check() { if "${@:2}" >/dev/null 2>&1; then ok "$1"; else bad "$1"; FAILED=1; fi; }
stream_answers() {
	local code
	code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 3 -H 'Connection: Upgrade' -H 'Upgrade: websocket' \
		-H 'Sec-WebSocket-Version: 13' -H 'Sec-WebSocket-Key: c25hcGlmeS1jaGVjay0xMg==' "http://127.0.0.1:$PORT/stream" || true)
	[ "$code" = 101 ]
}
clock_441() { "${DOCKER[@]}" exec "$(running_id)" sh -c 'timeout 3 pw-metadata -n settings 2>/dev/null | grep -q "clock.rate.*44100"'; }
pcm_32() { "${DOCKER[@]}" exec "$(running_id)" sh -c 'grep -q "sampleformat=44100:32:2&codec=pcm" /etc/snapserver.conf'; }
token_works() {
	encnode "$JS_HEAD"'const ws=new WebSocket("ws://127.0.0.1:'"$PORT"'/",{headers:{Authorization:"Bearer "+g("proxy.token")}});
	ws.onopen=()=>{ws.close();process.exit(0)};ws.onerror=()=>process.exit(1);setTimeout(()=>process.exit(1),4000)'
}

# --- Undo -----------------------------------------------------------------------

undo() {
	find_docker
	find_encore || die "No Encore server found."
	local b
	b=$(cat "$DIR/.snapify/config.before" 2>/dev/null || true)
	# Set up by an earlier version, which kept no record: its first backup is from before Snapify.
	[ -n "$b" ] || b=$(encnode 'const fs=require("fs");process.stdout.write(fs.readdirSync("/config").filter(f=>f.startsWith("config.yaml.snapify-")).sort()[0]||"")')
	[[ -z $b || $b =~ ^config\.yaml\.snapify-[0-9-]+$ ]] || die "Snapify's backup record is damaged: $DIR/.snapify/config.before"
	say "Stopping Encore…"
	compose stop >/dev/null 2>&1
	if [ -n "$b" ]; then
		encnode 'require("fs").copyFileSync("/config/'"$b"'","/config/config.yaml")'
		say "Restored config.yaml from before Snapify's setup"
	fi
	# The backups hold the Soloist key and the control token: don't leave them behind.
	encnode 'const fs=require("fs");for(const f of fs.readdirSync("/config"))if(f.startsWith("config.yaml.snapify-"))fs.unlinkSync("/config/"+f)'
	"${DOCKER[@]}" run --rm -v "$DATAVOL:/data" --entrypoint sh "$IMAGE" -c \
		'for p in /data/settings/Users/*-user/prefs.snapify-before; do [ -e "$p" ] && mv "$p" "${p%.snapify-before}" && echo "  Restored Spotify preferences"; done; true'
	rm -rf "$DIR/snapify"
	if [ -e "$DIR/.snapify/compose.snapify.yaml.before" ]; then
		mv "$DIR/.snapify/compose.snapify.yaml.before" "$DIR/compose.snapify.yaml"
		say "Restored your earlier compose.snapify.yaml"
	else
		rm -f "$DIR/compose.snapify.yaml"
	fi
	if [ -e "$DIR/.snapify/env.before" ]; then mv "$DIR/.snapify/env.before" "$DIR/.env"; else rm -f "$DIR/.env"; fi
	local files
	files=$(cat "$DIR/.snapify/compose-files.before" 2>/dev/null || true)
	rm -rf "$DIR/.snapify"
	# Start Encore with the same Compose files it ran with before.
	local args=() f
	IFS=: read -ra list <<<"$files"
	for f in "${list[@]}"; do args+=(-f "$f"); done
	compose ${args[@]+"${args[@]}"} up -d >/dev/null 2>&1 || die "Encore didn't start. See: cd $DIR && docker compose logs"
	ok "Encore is back to how it was. On the Q2, Snapify → Settings can clear the Encore address."
}

# A Spotify device name: printable, short, nothing a shell or YAML could misread.
valid_name() { [[ ${#1} -ge 1 && ${#1} -le 40 && $1 =~ ^[[:alnum:]][[:alnum:]\ ._\'()-]*$ ]]; }

# --- Main -----------------------------------------------------------------------

main() {
	printf '%sSnapify server setup%s\n' "$bold" "$off"
	say "${dim}Sets up Encore to send Spotify to your Q2 unaltered. Ctrl-C stops at any point.$off"

	step "Encore"
	find_docker
	FRESH=0
	if find_encore; then ok "Found Encore in $DIR"; else fresh_install; fi
	image_works || die "This Encore image isn't one Snapify's setup knows (it needs Node with fetch and WebSocket, and Encore's YAML library). Update Encore (docker compose pull && docker compose up -d in $DIR), or use the manual setup guide."
	encore_port
	wait_for "Waiting for Encore" 120 config_ready || die "Encore didn't finish starting. See: cd $DIR && docker compose logs"

	step "Console login and Soloist key"
	if [ "$(encnode "$JS_HEAD"'process.stdout.write(g("web.username")?"y":"")')" != y ]; then
		local user pass pass2
		say "Choose a login for Encore's web console (http://$(lan_ip)$([ "$PORT" = 80 ] || echo ":$PORT"))."
		ask user "Username" "admin"
		while :; do
			ask_secret pass "Password (8 or more characters)"
			ask_secret pass2 "Password again"
			[ ${#pass} -ge 8 ] && [ "$pass" = "$pass2" ] && break
			bad "The passwords must match and have 8 or more characters."
		done
		WEB_USER=$user WEB_PASS=$pass encnode 'const e=process.env,body=new URLSearchParams({username:e.WEB_USER,password:e.WEB_PASS,confirm:e.WEB_PASS});
			fetch("http://127.0.0.1:'"$PORT"'/setup",{method:"POST",body,redirect:"manual"}).then(r=>process.exit((r.headers.get("location")||"").includes("error")?1:0)).catch(()=>process.exit(1))' \
			-e WEB_USER -e WEB_PASS || die "Encore didn't accept the login."
		unset pass pass2
		ok "Console login created"
	else
		ok "Console login already set"
	fi
	SOLOIST_KEY=
	if [ "$(encnode "$JS_HEAD"'process.stdout.write(g("soloist.api_key")?"y":"")')" != y ]; then
		say "Paste your Soloist API key, from https://developer.spotify.com/documentation/soloist"
		say "(needs Spotify Premium). It isn't shown as you paste."
		while [ -z "$SOLOIST_KEY" ]; do ask_secret SOLOIST_KEY "Soloist API key"; done
	else
		ok "Soloist API key already set"
	fi
	DEVICE_NAME=
	local current
	current=$(encnode "$JS_HEAD"'process.stdout.write(String(g("soloist.device_name")||""))')
	if [ -z "$current" ]; then
		say "The name your phone shows for this server in Spotify's device list."
		while :; do
			ask DEVICE_NAME "Name in Spotify" "Snapify"
			valid_name "$DEVICE_NAME" && break
			bad "Use 1 to 40 letters, digits, spaces or - _ . ' ( )."
		done
		ok "Spotify will show it as $DEVICE_NAME"
	else
		ok "Spotify shows it as $current"
	fi

	step "Settings for unaltered audio"
	say "Snapify sets:"
	say "  • Audio clock fixed at 44.1 kHz, Spotify's rate, so nothing is resampled"
	say "  • Snapcast sends 32-bit PCM, which carries 16- and 24-bit music exactly"
	say "  • Encore's Listener on, so the Q2 gets audio through Encore's own address"
	say "  • Spotify's loudness normalization off (after pairing)"
	say "  • Spotify's volume held at 100%: the Q2 sets it, and you change volume on the Q2"
	say "${dim}Anyone on your home network can listen to Encore's stream. Never forward port $PORT to the internet.$off"
	say "${dim}Your current settings are backed up. Undo any time: $ME --undo$off"
	[ -w "$DIR" ] || die "Can't write to $DIR (it may belong to root). Run: sudo chown -R $(id -un) $DIR, then run this again. Nothing changed."
	mkdir -p "$DIR/.snapify"
	# From here Encore is stopped: whatever happens (an error, Ctrl-C), start it again.
	trap 'compose up -d >/dev/null 2>&1; die "Stopped. Encore was started again. Undo any changes: $ME --undo"' ERR INT TERM
	compose stop >/dev/null 2>&1
	# One backup, from before the first setup: running this again keeps it.
	if [ ! -s "$DIR/.snapify/config.before" ]; then
		# An earlier version's backup, if any, is the one from before Snapify.
		local first
		first=$(encnode 'const fs=require("fs");process.stdout.write(fs.readdirSync("/config").filter(f=>f.startsWith("config.yaml.snapify-")).sort()[0]||"")')
		if [ -z "$first" ]; then
			first=config.yaml.snapify-$STAMP
			encnode 'const fs=require("fs");fs.copyFileSync("/config/config.yaml","/config/'"$first"'")'
		fi
		printf '%s\n' "$first" >"$DIR/.snapify/config.before"
	fi
	SOLOIST_KEY=$SOLOIST_KEY DEVICE_NAME=$DEVICE_NAME encnode "$JS_HEAD$JS_CONFIG" -e SOLOIST_KEY -e DEVICE_NAME || {
		trap - ERR INT TERM
		compose up -d >/dev/null 2>&1
		exit 1
	}
	unset SOLOIST_KEY
	write_override
	trap - ERR INT TERM
	compose up -d >/dev/null 2>&1 || die "Encore didn't start with the new settings. Undo: $ME --undo"
	wait_for "Restarting Encore" 120 encore_up || die "Encore didn't come back. Undo: $ME --undo"
	ok "Settings applied"

	step "Pair with Spotify"
	if prefs_path; then
		ok "Spotify already paired"
	else
		local name
		name=$(encnode "$JS_HEAD"'process.stdout.write(String(g("soloist.device_name")))')
		say "On a phone or computer on this Wi-Fi, open Spotify, tap the devices icon,"
		say "and pick ${bold}$name$off. Play anything for a moment."
		wait_for "Waiting for Spotify pairing" 900 prefs_path || die "No pairing seen in 15 minutes. Run this again when you're ready."
		ok "Spotify paired"
	fi
	if normalization_off; then
		ok "Loudness normalization already off"
	else
		trap 'compose up -d >/dev/null 2>&1; die "Stopped. Encore was started again."' ERR INT TERM
		compose stop >/dev/null 2>&1
		set_normalization_off
		trap - ERR INT TERM
		compose up -d >/dev/null 2>&1
		wait_for "Restarting Encore" 120 encore_up || true
		ok "Loudness normalization off"
	fi

	step "Checks"
	FAILED=0
	wait_for "Waiting for audio" 60 clock_441 || true
	check "Audio clock at 44.1 kHz" clock_441
	check "Snapcast sends 32-bit PCM" pcm_32
	check "Audio stream answers at /stream" stream_answers
	check "Control token works" token_works
	check "Loudness normalization off" normalization_off
	[ "$FAILED" = 0 ] || say "Something above failed. Encore's log: cd $DIR && docker compose logs --tail 50"

	step "Link your Q2"
	link_q2 || exit 1
	printf '\n%sDone.%s Play a song from Snapify on the Q2. Snapify → Settings → Snapcast connection\n' "$bold" "$off"
	printf '→ Playback preferences shows "16-bit · unaltered" or "24-bit · unaltered".\n'
}

# Sourced (tests/server-script.sh): define the functions, run nothing.
[ "${BASH_SOURCE[0]}" = "$0" ] || return 0

case ${1:-} in
--undo) undo ;;
--link)
	find_docker
	find_encore || die "No Encore server found. Run this without --link first."
	encore_port
	link_q2
	;;
"") main ;;
*) die "Use: $ME [--link | --undo]" ;;
esac
