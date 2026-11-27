#!/usr/bin/env bash
# Captures every native example into a temp dir and checks it against the committed goldens.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT

"$root/scripts/capture-examples.sh" -o "$dir"
cd "$root"
go test ./test/examples -run TestNativeShape -count=1 -args -native-dir "$dir"
