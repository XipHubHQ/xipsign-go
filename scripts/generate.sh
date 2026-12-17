#!/bin/sh
# Makes the SDK from openapi.json, the API's document: scripts/sdk-document.jq writes the document it
# is generated from, openapi-generator 7.17.0 generates it with openapi-generator.yaml and the
# overrides in templates/, this script writes api_version.go from the document's info.version, and
# gofmt formats what was written. Nothing it writes is edited by hand. The generator is
# openapi-generator-cli on the PATH or, where OPENAPI_GENERATOR_JAR names one, that jar run by java.
# Nothing is fetched.
set -eu
cd "$(dirname "$0")/.."

generator() {
  if [ -n "${OPENAPI_GENERATOR_JAR:-}" ]; then
    java -jar "$OPENAPI_GENERATOR_JAR" "$@"
  else
    openapi-generator-cli "$@"
  fi
}
have=$(generator version)
if [ "$have" != 7.17.0 ]; then
  echo "openapi-generator is $have, and this SDK is generated with 7.17.0." >&2
  exit 1
fi

if ! version=$(jq -er '.info.version | select(test("^[0-9]{4}-[0-9]{2}-[0-9]{2}$"))' openapi.json); then
  echo "openapi.json's info.version is not a day, as 2026-09-26 is." >&2
  exit 1
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
jq -f scripts/sdk-document.jq openapi.json > "$work/openapi.json"

# What the generator wrote before goes first, so that a file the document no longer makes doesn't
# stay.
if [ -f .openapi-generator/FILES ]; then
  while IFS= read -r file; do
    case $file in *.go) rm -f -- "$file" ;; esac
  done < .openapi-generator/FILES
fi
generator generate -g go -i "$work/openapi.json" -o . -c openapi-generator.yaml -t templates

cat > api_version.go <<EOF
// Written by scripts/generate.sh from openapi.json's info.version.

package xipsign

// APIVersion is the version of XipSign's API this SDK is generated from, which every request names
// in its Xip-Version header.
const APIVersion = "$version"
EOF

grep '\.go$' .openapi-generator/FILES | xargs gofmt -w api_version.go
