#!/bin/sh
# Publishes the list of templates of main: asks for the key's password, packs
# the list here (scripts/templates-check.sh), signs it and uploads it. Servers
# take new templates only after this. Usage: scripts/sign-templates.sh
#
# Servers read the file templates.signed of the release "templates", which is
# marked as a pre-release and never as the latest one, so that nobody takes it
# for a version of capibox.
set -eu
tag=templates
cd "$(git rev-parse --show-toplevel)"
root="$PWD"
work="$(mktemp -d)"
trap 'cd "$root"; git worktree remove --force "$work/src" 2>/dev/null || true; rm -rf "$work"' EXIT
trap 'exit 130' INT TERM # so that Ctrl+C cleans up too
go run ./scripts/release-sign templates "$work/templates.json" -- scripts/templates-check.sh "$work"
[ -f "$work/templates.signed" ] || exit 0 # the check said why
if gh release view "$tag" >"$work/log" 2>&1; then
	gh release upload "$tag" "$work/templates.signed" --clobber
else
	gh release create "$tag" "$work/templates.signed" --prerelease --latest=false \
		--target "$(git -C "$work/src" rev-parse HEAD)" --title "Templates" \
		--notes "The signed list of templates. Servers download it from here; this is not a version of capibox."
fi
echo "The list is published: servers take it within 12 hours."
