#!/bin/sh
# Runs the container engine's tests and joins what the init of each container
# ran into cover-init.out, a cover profile.
set -eu
cd "$(dirname "$0")/.."
CAPIBOX_INIT_COVER=$(mktemp -d)
export CAPIBOX_INIT_COVER
go test -count=1 -cover ./internal/container
cat "$CAPIBOX_INIT_COVER"/*.out > cover-init.out
