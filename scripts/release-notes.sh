#!/bin/sh
# Print the changelog entry for a tag such as v1.2.3. Fails if the manifest has another version or
# the changelog has no entry for it.
set -eu

tag="${1:?usage: release-notes.sh <tag>}"
version="${tag#v}"
cd "$(dirname "$0")/.."

if ! grep -qF "\"version\": \"$version\"" manifest.json; then
	echo "manifest.json isn't at version $version" >&2
	exit 1
fi
notes="$(awk -v version="$version" '
	/^## / { found = ($2 == version); next }
	found
' CHANGELOG.md)"
if [ -z "$(printf '%s' "$notes" | tr -d '[:space:]')" ]; then
	echo "CHANGELOG.md has no entry for $version" >&2
	exit 1
fi
printf '%s\n' "$notes"
