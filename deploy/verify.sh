#!/bin/sh
# Checks that a release comes from Rivetron and that nothing in it was changed, added or left out.
# Usage: ./verify.sh [folder of the release] [public key]
# For an update, use the verify.sh and release.pub you already have, not the ones in the new release.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
pub=${2:-$here/release.pub}
case $pub in /*) ;; *) pub=$PWD/$pub ;; esac
cd "${1:-$here}"
fail() { echo "DO NOT USE THIS RELEASE: $1" >&2; exit 1; }

openssl dgst -sha256 -verify "$pub" -signature SHA256SUMS.sig SHA256SUMS > /dev/null 2>&1 ||
  fail "it is not signed with the key in $pub."
# An extra file can do harm too. Compose, for one, reads compose.override.yaml by itself.
listed=$(sed 's/^[0-9a-f]*  //' SHA256SUMS)
found=$(find . ! -type d ! -path ./SHA256SUMS ! -path ./SHA256SUMS.sig | LC_ALL=C sort | sed 's|^\./||')
[ "$listed" = "$found" ] || fail "files were added or left out."
if command -v sha256sum > /dev/null; then sha256sum -c SHA256SUMS > /dev/null 2>&1; else shasum -a 256 -c SHA256SUMS > /dev/null 2>&1; fi ||
  fail "a file was changed."
echo "This release is signed, and every file is as it was made."
echo "Key: $(openssl pkey -pubin -in "$pub" -outform DER | openssl dgst -sha256 -r | cut -c 1-64)"
