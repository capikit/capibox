#!/bin/sh
# Packs the list of templates of main, to be signed, unless it is published
# already. scripts/sign-templates.sh runs it, after the key is open, so nobody
# waits to type the password.
# Usage: scripts/templates-check.sh FOLDER (templates.json is left in it)
set -eu
work="$1"
git fetch -q origin main
git worktree add -q --detach "$work/src" origin/main
(cd "$work/src" && go run ./scripts/templates check >/dev/null) # changed, and still with the last number
serial() { grep -a -o '"serial": *[0-9]*' "$1" | head -n 1 | grep -o '[0-9]*$'; }
new="$(serial "$work/src/templates/published.json")"
old=0
# What gh prints goes to a file: on a terminal it first asks for its colours.
if gh release download templates --pattern templates.signed --dir "$work/now" >"$work/log" 2>&1; then
	old="$(serial "$work/now/templates.signed")"
fi
if [ "$new" -le "$old" ]; then
	echo "List $old is published already: there is nothing to sign."
	exit 0
fi
cd "$work/src"
go run ./scripts/templates pack "$work"
