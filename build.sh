#!/bin/sh
set -eu
cd "$(dirname "$0")"
stage=dist/.snapify
version=${SNAPIFY_VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}
rm -rf "$stage"
mkdir -p "$stage"
CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -trimpath -ldflags="-s -w -buildid= -X main.version=$version" -o "$stage/q2-snapify" .
cp card/q2app card/run card/icon.png card/icon-40.png card/cacert.pem LICENSE NOTICE LICENSE.golang LICENSE.q2-subsonic LICENSE.qr-code-generator README.md "$stage/"
mkdir -p "$stage/docs"
cp docs/*.md "$stage/docs/"
cp -f "$(go list -m -f '{{.Dir}}' golang.org/x/image)/LICENSE" "$stage/LICENSE.x-image"
cp -f "$(go list -m -f '{{.Dir}}' github.com/coder/websocket)/LICENSE.txt" "$stage/LICENSE.websocket"
chmod 755 "$stage/q2-snapify" "$stage/run"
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
    names = ["q2app", "run", "icon.png", "icon-40.png", "q2-snapify", "cacert.pem", "LICENSE", "NOTICE", "LICENSE.golang", "LICENSE.q2-subsonic", "LICENSE.qr-code-generator", "LICENSE.x-image", "LICENSE.websocket", "README.md"]
    names += [f"docs/{p.name}" for p in sorted(Path("docs").glob("*.md"))]
    for name in names:
        path = root / ".snapify" / name
        info = ZipInfo(f".snapify/{name}", (2026, 1, 1, 0, 0, 0))
        info.create_system = 3
        info.external_attr = (0o100000 | (path.stat().st_mode & 0o777)) << 16
        archive.writestr(info, path.read_bytes(), ZIP_DEFLATED)

server = Path("server/encore/snapify-server.sh").read_bytes()
(root / "snapify-server.sh").write_bytes(server)
(root / "snapify-server.sh").chmod(0o755)
import hashlib
(root / "snapify-server.sh.sha256").write_text(f"{hashlib.sha256(server).hexdigest()}  snapify-server.sh\n")
sums = "".join(f"{hashlib.sha256((root / n).read_bytes()).hexdigest()}  {n}\n" for n in ("q2-snapify.zip", "snapify-server.sh"))
(root / "SHA256SUMS").write_text(sums)
PY
