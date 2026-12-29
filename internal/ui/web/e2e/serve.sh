#!/bin/sh
# Starts a throwaway capibox for the browser tests: a fresh data folder,
# a throwaway master key and one administrator. Used by playwright.config.ts;
# never point it at a real data folder.
set -eu
BIN=${CAPIBOX_BIN:?set CAPIBOX_BIN to a built capibox binary}
DIR=$(mktemp -d "${TMPDIR:-/tmp}/capibox-e2e-XXXXXX")
trap 'rm -rf "$DIR"' EXIT INT TERM
export CAPIBOX_DATA_DIR="$DIR/data"
export CAPIBOX_PORT="${E2E_PORT:-7891}"
# The ready structures of this very source, as the server's own.
mkdir -p "$DIR/data/templates"
cp ../../../templates/*.yaml "$DIR/data/templates/"
# The people of the tests (fixtures.ts, member) come from addresses of their own.
export CAPIBOX_TRUSTED_PROXIES="127.0.0.1,::1"
"$BIN" local keygen > "$DIR/master.key"
chmod 600 "$DIR/master.key"
export CAPIBOX_MASTER_KEY_FILE="$DIR/master.key"
CAPIBOX_NEW_PASSWORD="${E2E_PASSWORD:?}" "$BIN" local user create --admin --email "${E2E_EMAIL:?}" --name "Test person" >/dev/null
"$BIN" local run
