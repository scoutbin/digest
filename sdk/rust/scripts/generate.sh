#!/bin/sh
# Regenerates src/types.rs from the schema. Requires: cargo install cargo-typify (0.11.0)
set -eu
cd "$(dirname "$0")/.."
cargo typify --no-builder ../../schema/digest-1.schema.json --output src/types.rs
