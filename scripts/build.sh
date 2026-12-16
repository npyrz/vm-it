#!/bin/sh
# Builds every release file into dist/. The web UI has to be built first:
#   cd web && npm ci && npm run build
# Usage: scripts/build.sh v1.2.3
set -eu
cd "$(dirname "$0")/.."
version=${1:?say which version, for example: scripts/build.sh v0.1.0}
[ -f web/dist/index.html ] || { echo "web/dist is empty; build the web UI first" >&2; exit 1; }

rm -rf dist && mkdir -p dist
export CGO_ENABLED=0
flags="-s -w -X github.com/npyrz/vm-it/internal/app.Version=$version"

for target in linux/amd64 linux/arm64 linux/arm linux/386 darwin/arm64 darwin/amd64 windows/amd64 windows/arm64 windows/386; do
  os=${target%/*} arch=${target#*/} ext=""
  [ "$os" = windows ] && ext=.exe
  echo "vmit $os $arch"
  GOOS=$os GOARCH=$arch GOARM=6 go build -trimpath -ldflags "$flags" -o "dist/vmit-$os-$arch$ext" ./cmd/vmit
done

# The app's icon and version, as Windows wants them.
(cd cmd/vmit-desktop && env -u GOOS -u GOARCH go generate)
for arch in amd64 arm64; do
  echo "vmit-desktop windows $arch"
  GOOS=windows GOARCH=$arch go build -trimpath -ldflags "$flags -H windowsgui" -o "dist/vmit-desktop-windows-$arch.exe" ./cmd/vmit-desktop
done

(cd dist && sha256sum -- * > SHA256SUMS)
