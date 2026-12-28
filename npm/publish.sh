#!/usr/bin/env bash
# Publishes the packages in dist/npm, which `go run ./release v1.2.3` writes.
# Packages that already have this version are skipped, so it can be run again
# after a failure. A version such as 1.2.3-rc.1 doesn't become the latest one.
set -euo pipefail
cd "$(dirname "$0")/.."

# npm takes a package at once, but it can be minutes before anyone can install it.
# The launcher needs the others, so it waits for them: without its binary it would
# install and then not run. npm looks a version up in the package's listing before
# it downloads the file, so both have to be there.
wait_for() {
  local registry=https://registry.npmjs.org
  local file="$registry/$1/-/${1#@factbed/}-$2.tgz" listing="$registry/${1/\//%2f}"
  for _ in {1..120}; do
    if curl -fsS -o /dev/null "$file" 2>/dev/null &&
      curl -fsS "$listing" 2>/dev/null | node -e '
        const { versions } = JSON.parse(require("fs").readFileSync(0, "utf8"))
        process.exit(process.argv[1] in versions ? 0 : 1)
      ' "$2" 2>/dev/null; then return; fi
    sleep 10
  done
  echo "$1 $2 can't be installed after 20 minutes. Run this again later." >&2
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
    echo "Waiting until the other packages can be installed"
    for other in dist/npm/cli-*; do wait_for "@factbed/$(basename "$other")" "$version"; done
    # Copies of the old listings are served for up to 5 minutes (max-age=300)
    echo "Waiting 5 more minutes, until no old listing is left"
    sleep 300
  fi
  tag=latest
  if [[ "$version" == *-* ]]; then tag=next; fi
  npm publish "./$dir" --access public --tag "$tag"
done
