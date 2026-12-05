#!/bin/sh
# Linux / WSL, Go 1.24.0 and GNU tar.
set -eu
repo=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
dest=${1:-"$repo/packages/XIAOSEEK-S12A.tar.gz"}
case "$dest" in /*) ;; *) dest="$PWD/$dest";; esac
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
pkg="$tmp/XIAOSEEK-S12A"
mkdir -p "$pkg/licenses" "$(dirname "$dest")"
cd "$repo/clients/s12a"
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -mod=readonly -trimpath -buildvcs=false -ldflags '-s -w -buildid=' -o "$tmp/client" ./cmd/voice
gzip -n -9 -c "$tmp/client" > "$pkg/client.gz"
cp package/install.sh package/launch.sh package/xiaoseek-s12a package/config.example.json "$pkg/"
cp "$repo/docs/s12a.md" "$pkg/README.md"
cp "$repo/LICENSE" "$repo/NOTICE" "$repo/licenses/Go.txt" "$repo/licenses/Gorilla-WebSocket.txt" "$repo/licenses/XiaoSeek-NOTICE.txt" "$pkg/licenses/"
mp3_dir=$(go list -mod=readonly -m -f '{{.Dir}}' github.com/hajimehoshi/go-mp3)
cp "$mp3_dir/LICENSE" "$pkg/licenses/go-mp3-LICENSE.txt"
chmod 755 "$pkg" "$pkg/licenses" "$pkg/install.sh" "$pkg/launch.sh" "$pkg/xiaoseek-s12a"
chmod 644 "$pkg/client.gz" "$pkg/config.example.json" "$pkg/README.md" "$pkg/licenses/"*
(cd "$pkg" && sha256sum client.gz config.example.json install.sh launch.sh xiaoseek-s12a README.md licenses/* > SHA256SUMS)
chmod 644 "$pkg/SHA256SUMS"
tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -C "$tmp" -cf "$tmp/pkg.tar" XIAOSEEK-S12A
gzip -n -6 -c "$tmp/pkg.tar" > "$tmp/pkg.gz"
install -m 644 "$tmp/pkg.gz" "$dest"
