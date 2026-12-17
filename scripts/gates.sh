#!/bin/sh
# The repository's gate, run before every push: the SDK as openapi.json generates it, failing on any
# drift, then gofmt, go vet and go build, and the generated client found free of request and response
# dumps. The specs run by scripts/test.sh, in the test workflow and before each release, not here.
# Nothing is fetched: the module requires nothing beyond Go's standard library.
set -eu
cd "$(dirname "$0")/.."
# The scan for keys before each push, .githooks/pre-push, is turned on in each clone that runs the gate.
if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then git config core.hooksPath .githooks || true; fi
export GOTOOLCHAIN=local GOPROXY=off GOFLAGS='-mod=readonly -p=2'

sh scripts/generate.sh

# The tree as the generate left it, against the commit: a file that differs, is new or is gone fails
# the gate.
changed=$(git status --porcelain --untracked-files=all)
if [ -n "$changed" ]; then
  echo "the tree differs from its commit after generating: run scripts/generate.sh and commit it." >&2
  echo "$changed" >&2
  exit 1
fi

unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
  echo "gofmt would rewrite:" >&2
  echo "$unformatted" >&2
  exit 1
fi
go vet ./...
go build ./...
if grep -rnE 'DumpRequest|DumpResponse|cfg\.Debug' --include='*.go' .; then
  echo "the generated client can write a request or a response to the log: see templates/." >&2
  exit 1
fi
echo "Gates: GREEN"
