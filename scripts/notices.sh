#!/bin/sh
# Prints the third-party license notices of a build. Run from the repository root,
# after the front-end has been built. It needs Go, and may download modules.
set -eu

cat web/dist/THIRD_PARTY_NOTICES.txt

notice() { # title, folder
  printf '\n------------------------------------------------------------------------\n%s\n' "$1"
  files=$(find "$2" -maxdepth 1 -type f ! -name '*.go' \
    \( -iname '*licen[sc]e*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'patents*' \) | sort)
  if [ -z "$files" ]; then
    echo "warning: no license file for $1" >&2
  fi
  for f in $files; do
    printf '\n'
    cat "$f"
  done
}

notice "Go standard library and runtime ($(go env GOVERSION))" "$(go env GOROOT)"
modules=$(go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./server)
printf '%s\n' "$modules" | sort -u | while read -r path version dir; do
  if [ -n "$path" ]; then
    notice "$path $version" "$dir"
  fi
done
