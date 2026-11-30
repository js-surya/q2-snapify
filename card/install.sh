#!/bin/sh
# Run with the Q2 shut down and its card mounted on your computer, or with
# Streaming Services stopped when running on the Q2 itself.
set -eu
fail() { printf '%s\n' "$*" >&2; exit 1; }
[ "$#" -eq 1 ] || fail 'Usage: sh .snapify/install.sh /path/to/card'
root=$(CDPATH= cd -- "$1" && pwd)
app="$root/.snapify"
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
[ "$here" = "$app" ] || fail 'Extract the Snapify ZIP at the card root first, then run its .snapify/install.sh.'
[ -f "$root/.vault/q2app" ] || fail 'Install Q2 Vault on this card first.'
for file in q2-snapify spotify-run run q2app; do
    [ -s "$app/$file" ] || fail "Missing package file: $file"
done
if [ "$root" = /mnt/mmc ] && [ -f /tmp/q2-librespot ] && kill -0 "$(cat /tmp/q2-librespot)" 2>/dev/null; then
    fail 'Stop Streaming Services before installing Snapify.'
fi
backup="$app/spotify-backup"
if [ ! -d "$backup" ]; then
    [ ! -e "$root/.spotify/snapify-adapter" ] || fail 'Existing Snapify adapter has no original backup. Restore Spotify first.'
    for file in librespot run aplay.sh; do
        [ -s "$root/.spotify/$file" ] || fail "Install and open the original Spotify app first; missing .spotify/$file"
    done
    if cmp -s "$root/.spotify/librespot" "$app/q2-snapify"; then
        fail 'The installed player is already Snapify, but no original Spotify backup exists.'
    fi
    temp=$(mktemp -d "$app/.spotify-backup.XXXXXX")
    trap 'rm -rf "$temp"' EXIT HUP INT TERM
    for file in librespot run aplay.sh; do cp -p "$root/.spotify/$file" "$temp/$file"; done
    mv "$temp" "$backup"
    trap - EXIT HUP INT TERM
fi
for file in librespot run aplay.sh; do
    [ -s "$backup/$file" ] || fail "Incomplete original Spotify backup: $file. Nothing installed."
done
cp "$backup/librespot" "$app/q2-catalog.next"
chmod 755 "$app/q2-catalog.next"
mv "$app/q2-catalog.next" "$app/q2-catalog"
cp "$app/spotify-run" "$root/.spotify/run.next"
chmod 755 "$app/run" "$app/q2-snapify" "$root/.spotify/run.next"
mv "$root/.spotify/run.next" "$root/.spotify/run"
: > "$root/.spotify/snapify-adapter"
printf '%s\n' 'Installed Snapify. Original Spotify files are backed up in .snapify/spotify-backup.' \
    'Safely eject the card. Open Library > Apps > Snapify Setup to configure Encore.' \
    'After selecting a backend, stop Streaming Services and reopen Spotify.'
