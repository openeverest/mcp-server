#!/bin/sh

set -eu

version=${1:-dev}
output_dir=${2:-dist}

case "$version" in
	''|*/*|*..*|*[!A-Za-z0-9._-]*)
		echo "invalid version: $version" >&2
		exit 1
		;;
esac

mkdir -p "$output_dir"
work_dir=$(mktemp -d)
trap 'rm -rf "$work_dir"' EXIT

for os in linux darwin windows; do
	for arch in amd64 arm64; do
		name=openeverest-mcp
		if [ "$os" = windows ]; then
			name=$name.exe
		fi
		binary=$work_dir/$os-$arch/$name
		mkdir -p "$(dirname "$binary")"
		CGO_ENABLED=0 GOOS=$os GOARCH=$arch \
			go build -trimpath \
			-ldflags "-s -w -X github.com/openeverest/mcp-server/internal/server.Version=$version" \
			-o "$binary" ./cmd/openeverest-mcp
		archive="$output_dir/openeverest-mcp_${version}_${os}_${arch}.tar.gz"
		tar -C "$(dirname "$binary")" -czf "$archive" "$name"
		rm "$binary"
	done
done

(
	cd "$output_dir"
	sha256sum openeverest-mcp_*.tar.gz > checksums.txt
)
