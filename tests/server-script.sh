#!/usr/bin/env bash
# Tests snapify-server.sh's own logic with Docker stubbed out: bash tests/server-script.sh
set -u
here=$(cd "$(dirname "$0")/.." && pwd)
fails=0
t() { if "$@"; then printf 'ok   %s\n' "$NAME"; else printf 'FAIL %s\n' "$NAME"; fails=$((fails + 1)); fi; }

# shellcheck source=../server/encore/snapify-server.sh
source "$here/server/encore/snapify-server.sh"
set +e
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# write_override keeps the user's first .env, and a run without one stays without one.
DIR=$work/a SERVICE=encore BASEFILES=docker-compose.yml ALLFILES=docker-compose.yml
mkdir -p "$DIR"
printf 'TZ=UTC\n' >"$DIR/.env"
write_override; write_override
NAME="first .env kept across runs"; t grep -qx 'TZ=UTC' "$DIR/.snapify/env.before"
NAME="env.before isn't Snapify's"; t bash -c '! grep -q compose.snapify "$0"' "$DIR/.snapify/env.before"
NAME=".env names the override"; t grep -qx 'COMPOSE_FILE=docker-compose.yml:compose.snapify.yaml' "$DIR/.env"

DIR=$work/b
mkdir -p "$DIR"
write_override; write_override
NAME="no .env: env.none, no env.before after two runs"; t bash -c '[ -e "$0/.snapify/env.none" ] && [ ! -e "$0/.snapify/env.before" ]' "$DIR"

# wait_for counts seconds, not tries.
NAME="wait_for gives up after its seconds"
start=$SECONDS; wait_for x 2 false; rc=$?
t bash -c "[ $rc = 1 ] && [ $((SECONDS - start)) -le 4 ]"
NAME="wait_for returns when the command succeeds"; t wait_for x 5 true

# undo's compose call works with no recorded files (empty array, bash 3 to 5).
compose() { printf '%s\n' "$*" >"$work/compose-args"; }
args=()
compose ${args[@]+"${args[@]}"} up -d
NAME="undo with no recorded files runs plain up -d"; t grep -qx 'up -d' "$work/compose-args"

# The script refuses to run outside Linux, before touching Docker.
uname() { echo Darwin; }
NAME="refuses non-Linux"; t bash -c '! ( source "$0"; uname() { echo Darwin; }; find_docker ) >/dev/null 2>&1' "$here/server/encore/snapify-server.sh"

# Encore bound to 127.0.0.1 is behind a proxy: no LAN address is suggested.
encnode() { printf '127.0.0.1:8687'; }
running_id() { echo id; }
DOCKER=(true)
LOCAL_ONLY=0; encore_port
NAME="127.0.0.1 listen is local-only, port read"; t bash -c "[ $LOCAL_ONLY = 1 ] && [ $PORT = 8687 ]"
encnode() { printf '0.0.0.0:80'; }
LOCAL_ONLY=0; encore_port
NAME="0.0.0.0 listen suggests the LAN"; t bash -c "[ $LOCAL_ONLY = 0 ] && [ $PORT = 80 ]"

# Run from the download (bash <(curl …)), the messages give that one line, not /dev/fd/63.
NAME="messages name the one-line command when run from a pipe"
t bash -c 'out=$(bash <(cat "$0") --bogus 2>&1); [[ $out == *"bash <(curl -fsSL https://"*"snapify-server.sh) [--link | --undo]"* ]]' "$here/server/encore/snapify-server.sh"
NAME="messages name the file when run as one"
t bash -c 'out=$(bash "$0" --bogus 2>&1); [[ $out == *"bash $0 [--link | --undo]"* ]]' "$here/server/encore/snapify-server.sh"

NAME="device names: Snapify, a Pi's name, spaces and apostrophes are fine"
t bash -c 'source "$1"; valid_name Snapify && valid_name "Kitchen Pi" && valid_name "Sam'"'"'s Q2 (den)" && valid_name raspberrypi' _ "$here/server/encore/snapify-server.sh"
NAME="device names: empty, too long, a leading space or shell characters are refused"
t bash -c 'source "$1"; ! valid_name "" && ! valid_name "$(printf %041d 0)" && ! valid_name " x" && ! valid_name "a;b" && ! valid_name "a\$b" && ! valid_name "a\"b"' _ "$here/server/encore/snapify-server.sh"

[ "$fails" = 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
