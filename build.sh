#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

mkdir -p build
rm -rf build/terminax-linux-amd64 build/terminax-linux-arm64 \
	build/terminax-windows-amd64 build/terminax-windows-arm64 \
	build/terminax-darwin-amd64 build/terminax-darwin-arm64
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

targets=(
	"linux amd64"
	"linux arm64"
	"windows amd64"
	"windows arm64"
	"darwin amd64"
	"darwin arm64"
)

for target in "${targets[@]}"; do
	set -- $target
	os=$1
	arch=$2
	name="terminax-${os}-${arch}"
	binary="terminax"
	if [ "$os" = "windows" ]; then
		binary="terminax.exe"
	fi
	stage="${work}/${name}"
	mkdir -p "$stage"
	printf 'building %s/%s...\n' "$os" "$arch"
	CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "-s -w" -o "${stage}/${binary}" .
	cp README.md LICENSE THIRD_PARTY.md "$stage/"
	cp -R third_party "$stage/"
	tar -czf "build/${name}.tar.gz" -C "$work" "$name"
	printf 'packed build/%s.tar.gz\n' "$name"
done
