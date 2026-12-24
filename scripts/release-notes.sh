#!/bin/sh
# Prints the CHANGELOG.md section for a tag: sh scripts/release-notes.sh v1.0.0
# A pre-release tag such as v1.0.0-rc.1 uses the section of 1.0.0.
set -eu
version=${1#v}
version=${version%%-*}
notes=$(awk -v heading="## [$version]" '
  index($0, heading) == 1 { found = 1; next }
  /^## / { found = 0 }
  found' CHANGELOG.md | sed '/./,$!d')
if [ -z "$notes" ]; then
  echo "CHANGELOG.md has no section for $version" >&2
  exit 1
fi
printf '%s\n' "$notes"
