#!/usr/bin/env sh
set -eu

project_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
output_dir="$project_root/internal/assets/payload"
release_base=https://github.com/lovitus/hans/releases/download/v1.7.0
mkdir -p "$output_dir"

fetch_asset() {
	asset_name=$1
	expected=$2
	tmp="$output_dir/.${asset_name}.download"
	curl --fail --location --silent --show-error "$release_base/$asset_name-hans" -o "$tmp"
	actual=$(shasum -a 256 "$tmp" | awk '{print $1}')
	if [ "$actual" != "$expected" ]; then
		rm -f "$tmp"
		printf 'Hans release checksum mismatch for %s: got %s, want %s\n' "$asset_name" "$actual" "$expected" >&2
		exit 1
	fi
	gzip -n -9 -c "$tmp" > "$output_dir/$asset_name.gz"
	rm -f "$tmp"
}

fetch_asset hans-macos-arm64 64f97005304d50c8dc44d13c09feb7cd36d86b508a3292a295a8058ebc26befc
fetch_asset hans-macos-amd64 d95312d19fcd8dc517a20d7dd7724fffb7dc5402c7a7575f9158487c9965f3b0
