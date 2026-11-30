#!/bin/sh
set -eu
cd "$(dirname "$0")"
stage=dist/.snapify
mkdir -p "$stage"
CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -trimpath -ldflags="-s -w -buildid=" -o "$stage/q2-snapify" .
cp card/q2app card/run card/spotify-run card/install.sh card/restore.sh card/cacert.pem LICENSE NOTICE LICENSE.golang LICENSE.q2-subsonic LICENSE.qr-code-generator README.md "$stage/"
mkdir -p "$stage/docs"
cp docs/*.md "$stage/docs/"
cp -f "$(go list -m -f '{{.Dir}}' golang.org/x/image)/LICENSE" "$stage/LICENSE.x-image"
cp -f "$(go list -m -f '{{.Dir}}' github.com/coder/websocket)/LICENSE.txt" "$stage/LICENSE.websocket"
chmod 755 "$stage/q2-snapify" "$stage/run" "$stage/spotify-run" "$stage/install.sh" "$stage/restore.sh"
python3 - <<'PY'
from pathlib import Path
import struct
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo

root = Path("dist")
# Q2 kernels require the NaN2008 ELF flag, including for Go soft-float binaries.
binary = root / ".snapify/q2-snapify"
data = bytearray(binary.read_bytes())
if data[:7] != b"\x7fELF\x01\x01\x01" or struct.unpack_from("<H", data, 18)[0] != 8:
    raise SystemExit("expected a 32-bit little-endian MIPS ELF")
flags, = struct.unpack_from("<I", data, 36)
struct.pack_into("<I", data, 36, flags | 0x400)
binary.write_bytes(data)
with ZipFile(root / "q2-snapify.zip", "w", ZIP_DEFLATED) as archive:
    names = ["q2app", "run", "spotify-run", "install.sh", "restore.sh", "q2-snapify", "cacert.pem", "LICENSE", "NOTICE", "LICENSE.golang", "LICENSE.q2-subsonic", "LICENSE.qr-code-generator", "LICENSE.x-image", "LICENSE.websocket", "README.md"]
    names += [f"docs/{p.name}" for p in sorted(Path("docs").glob("*.md"))]
    for name in names:
        path = root / ".snapify" / name
        info = ZipInfo(f".snapify/{name}", (2026, 1, 1, 0, 0, 0))
        info.create_system = 3
        info.external_attr = (0o100000 | (path.stat().st_mode & 0o777)) << 16
        archive.writestr(info, path.read_bytes(), ZIP_DEFLATED)

with ZipFile(root / "snapify-server-setup.zip", "w", ZIP_DEFLATED) as archive:
    for name in ("Dockerfile", "snapcast-pipewire-24.patch", "30-snapify-clock.conf", "soloist-sink.conf", ".dockerignore", "snapserver16.conf", "stream16.bundle", "stream16/run", "stream16/type", "stream16/dependencies.d/pipewire", "stream16/dependencies.d/wireplumber"):
        archive.write(Path("server/encore") / name, "snapify-server/" + name)
    archive.write("server/encore/compose.snapify.yaml", "compose.snapify.yaml")
    for name in ("lossless-audio.md", "24-bit-validation.md", "userspace-improvements.md"):
        archive.write(Path("docs") / name, name)
    archive.writestr("README.md", "# Snapify server setup\n\nFollow [the setup guide](lossless-audio.md). See [validation results](24-bit-validation.md).\n")
PY
