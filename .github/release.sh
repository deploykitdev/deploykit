#!/usr/bin/env bash
set -euo pipefail

version=$1
mkdir -p "$2"
out=$(cd "$2" && pwd)
cd "$(dirname "$0")/.."

build() {
  local name=$1 os=$2 arch=$3
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
    -ldflags "-s -w -X main.version=$version" -o "$out/$name-$os-$arch" "./cmd/$name"
}

go generate ./ui
DEPLOYKIT_VERSION=$version go generate ./agentdist
cp agentdist/dist/deploykit-agent-* "$out"

for arch in amd64 arm64; do
  build deploykit linux "$arch"
  build deployctl linux "$arch"
  build deployctl darwin "$arch"
done

cd "$out"
sha256sum -- deploy* > SHA256SUMS
