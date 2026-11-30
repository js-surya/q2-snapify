#!/bin/sh
set -eu
fail() { printf '%s\n' "$*" >&2; exit 1; }
[ "$#" -eq 1 ] || fail 'Usage: sh .snapify/restore.sh /path/to/card'
root=$(CDPATH= cd -- "$1" && pwd)
backup="$root/.snapify/spotify-backup"
for file in librespot run aplay.sh; do
    [ -s "$backup/$file" ] || fail "Missing original Spotify backup: $file. Nothing restored."
done
if [ -f "$backup/manifest.sha256" ]; then
    if command -v sha256sum >/dev/null 2>&1; then
        (cd "$backup" && sha256sum -c manifest.sha256 >/dev/null) || fail 'Original Spotify backup checksum failed. Nothing restored.'
    elif command -v shasum >/dev/null 2>&1; then
        (cd "$backup" && shasum -a 256 -c manifest.sha256 >/dev/null) || fail 'Original Spotify backup checksum failed. Nothing restored.'
    else
        fail 'A SHA-256 tool is required to verify the original Spotify backup.'
    fi
fi
if [ "$root" = /mnt/mmc ] && [ -f /tmp/q2-librespot ] && kill -0 "$(cat /tmp/q2-librespot)" 2>/dev/null; then
    fail 'Stop Streaming Services before restoring Spotify.'
fi
for file in librespot run aplay.sh; do
    cp -p "$backup/$file" "$root/.spotify/$file.next"
    mv "$root/.spotify/$file.next" "$root/.spotify/$file"
done
rm -f "$root/.spotify/snapify-adapter" "$root/.snapify/encore-enabled"
printf '%s\n' 'Restored the original Spotify player, launcher and output script.' \
    'Your Spotify cache, Snapify settings and saved Vault token were kept.' \
    'Safely eject the card, then reboot the Q2 or reopen Spotify after stopping Streaming Services.'
