# Releasing

A version tag on `main` is a release. A tag on any other commit fails:

```bash
git tag -a v1.2.3 -m "What is new, in a sentence."
git push origin v1.2.3
```

`.github/workflows/release.yml` builds the binaries once and puts them on GitHub
Releases with their checksums. npm and Homebrew get the same files. A version
such as `v1.2.3-rc.1` is a prerelease: npm has it as `next`, and Homebrew is left
as it is.

To see what a release would have, without publishing anything:

```bash
go run ./release v1.2.3   # writes dist/
```

## Setting it up, once

**npm.** GitHub can only publish a package that exists, so the first version of
each one is published by hand, from the tag of a release that is on GitHub:

```bash
go run ./release v1.2.3 &&
  curl -fsSL https://github.com/factbed/cli/releases/download/v1.2.3/checksums.txt | diff - dist/checksums.txt &&
  npm/publish.sh
```

It publishes only if the files are the ones on GitHub: a version on npm can't be
replaced.

Then make `release.yml` in `factbed/cli` the
[trusted publisher](https://docs.npmjs.com/trusted-publishers) of all seven
packages, `@factbed/cli` and one for each platform, and set the repository
variable `PUBLISH_NPM` to `true`. There is no npm token to keep.

**Homebrew.** Add a deploy key with write access to `factbed/homebrew-tap`, put its
private half in this repo's secret `TAP_DEPLOY_KEY`, and set the repository
variable `PUBLISH_TAP` to `true`. Until then, copy `factbed.rb` from the release to
`Formula/` in the tap.
