#!/usr/bin/env bash
# Publishes the packages in dist/npm, which `go run ./release v1.2.3` writes.
# Packages that already have this version are skipped, so it can be run again
# after a failure. A version such as 1.2.3-rc.1 doesn't become the latest one.
set -euo pipefail
cd "$(dirname "$0")/.."

# npm takes a package at once, but it can be minutes before anyone can download
# it. The launcher needs the others, so it waits for them: without its binary it
# would install and then not run.
wait_for() {
  local url="https://registry.npmjs.org/$1/-/${1#@factbed/}-$2.tgz"
  for _ in {1..120}; do
    if curl -fsS -o /dev/null "$url" 2>/dev/null; then return; fi
    sleep 10
  done
  echo "$1 $2 can't be downloaded after 20 minutes. Run this again later." >&2
  exit 1
}

for dir in dist/npm/cli-* dist/npm/cli; do
  name="$(node -p 'require(process.argv[1]).name' "$PWD/$dir/package.json")"
  version="$(node -p 'require(process.argv[1]).version' "$PWD/$dir/package.json")"
  if npm view "$name@$version" version 2>/dev/null | grep -q .; then
    echo "$name $version is already published"
    continue
  fi
  if [[ "$dir" == dist/npm/cli ]]; then
    echo "Waiting until the other packages can be downloaded"
    for other in dist/npm/cli-*; do wait_for "@factbed/$(basename "$other")" "$version"; done
  fi
  tag=latest
  if [[ "$version" == *-* ]]; then tag=next; fi
  npm publish "./$dir" --access public --tag "$tag"
done
