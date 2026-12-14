#!/usr/bin/env bash
# Run from the project root on a test server. Optional input is a captured
# {before, after} pair of browser settings for oxidns_fields_generation.json.
set -euo pipefail
version=$(oxidns --version)
if [[ "$version " != 'oxidns 1.7.1 '* ]]; then
  echo "Expected OxiDNS 1.7.1, found $version" >&2
  exit 1
fi
echo "$version"
if (( $# > 1 )); then
  echo "Usage: bash $0 [browser-settings.json]" >&2
  exit 2
fi
export BROWSER_SETTINGS=""
if [[ $# == 1 ]]; then
  BROWSER_SETTINGS=$(realpath "$1")
fi
overlay=$(mktemp)
trap 'rm -f "$overlay"' EXIT
cd server
echo '{"Replace":{"internal/api/oxidns/fields_generation_test.go":"../scripts/tests/oxidns_fields_generation_test.go"}}' > "$overlay"
go test -overlay="$overlay" -count=1 -v -run '^TestOxiDNSFieldsGeneration$' ./internal/api/oxidns
