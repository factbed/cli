#!/usr/bin/env bash
# Publishes the packages in dist/npm, which `go run ./release v1.2.3` writes.
# Packages that already have this version are skipped, so it can be run again
# after a failure. A version such as 1.2.3-rc.1 doesn't become the latest one.
set -euo pipefail
cd "$(dirname "$0")/.."

# The launcher goes last: it needs the others
for dir in dist/npm/cli-* dist/npm/cli; do
  name="$(node -p 'require(process.argv[1]).name' "$PWD/$dir/package.json")"
  version="$(node -p 'require(process.argv[1]).version' "$PWD/$dir/package.json")"
  if npm view "$name@$version" version 2>/dev/null | grep -q .; then
    echo "$name $version is already published"
    continue
  fi
  tag=latest
  if [[ "$version" == *-* ]]; then tag=next; fi
  npm publish "./$dir" --access public --tag "$tag"
done
