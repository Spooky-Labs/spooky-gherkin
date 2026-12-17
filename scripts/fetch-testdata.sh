#!/usr/bin/env bash
# Fetches Cucumber's Gherkin conformance corpus (testdata/good and
# testdata/bad, with the expected tokens, ASTs, pickles and errors) at the
# tag of the Gherkin module go.mod pins, into testdata/gherkin.
set -euo pipefail
cd "$(dirname "$0")/.."
version="$(go list -m -f '{{.Version}}' github.com/cucumber/gherkin/go/v43)"
dest=testdata/gherkin
if [ -f "$dest/.tag" ] && [ "$(cat "$dest/.tag")" = "$version" ]; then
  echo "testdata/gherkin is already at $version"
  exit 0
fi
rm -rf "$dest"
git -c advice.detachedHead=false clone --quiet --depth=1 --filter=blob:none --sparse \
  --branch="$version" https://github.com/cucumber/gherkin.git "$dest"
git -C "$dest" sparse-checkout set --no-cone /testdata/ /LICENSE
echo "$version" > "$dest/.tag"
echo "testdata/gherkin is at $version"
