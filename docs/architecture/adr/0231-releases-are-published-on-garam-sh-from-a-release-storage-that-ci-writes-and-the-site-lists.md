# ADR 0231: Releases are published on garam.sh from a release storage that CI writes and the site lists

> Status: accepted; decision 2 superseded in part by [ADR-0242](./0242-a-release-upload-sends-a-large-file-as-multipart-and-marks-each-object-with-its-cache-lifetime.md)
> Date: 2026-12-12

Drafted for #2486, which reserves no number: 0231 is the next free one
after 0230 in the open pull requests.

## Context

- **The decision.** Releases, the desktop app included, are published on
  garam.sh, not on GitHub Releases or GitHub Pages. CI may run on
  GitHub; the finished files go to garam.sh. The packages carry no open
  license, and the package signing key's fingerprint is shown on the
  site
  ([discussion 9, comment 20320894](https://github.com/garamsh/discussions/discussions/9#discussioncomment-20320894),
  [comment 20320931](https://github.com/garamsh/discussions/discussions/9#discussioncomment-20320931)).
- **What exists.** `.github/workflows/release.yml` publishes images and
  the chart on a `v*` tag and makes a GitHub release that carries image
  digests only. `make package` builds the `garam` `.deb`, `.rpm` and
  Arch package ([ADR-0217](./0217-one-garam-package-carries-the-desktop-app-the-connector-and-the-daemon.md))
  and nothing uploads them. The site is a Next.js app with no data of
  its own.

## Decision

1. **The release storage is an S3-compatible object store.** It is
   RustFS on aurora (#2554), written at `https://s3.garam.sh`
   (bucket `releases`, path-style) and read publicly at
   `https://dl.garam.sh`. Under the `garam/` prefix, `<version>/<file>`
   holds a release's packages and their `.sig` files, `index.json` lists
   releases newest first, and `signing-key.asc` is the public key. The
   site reads `https://dl.garam.sh/garam` (`site.releasesUrl`,
   `GARAM_RELEASES_URL`) and holds no credential for it. Nothing in the
   code is the vendor's beyond the S3 protocol: another S3-compatible
   store replaces it by changing the endpoint, bucket and public
   address.
2. **A release tag's `packages` job writes it** through
   `tooling/release-publish.sh`. It builds with `make package`, then the
   script refuses a file of 100 MB or more, and any file whose public
   address `https://dl.garam.sh/garam/<version>/<file>` does not answer
   404 (200 means published and is never replaced; any other answer
   stops), before it sends anything. The key is write-only, so nothing
   reads through it. The new `index.json` is built by
   `tooling/release-index.mjs` from the public one: a 404 is an empty
   list, a 200 that is empty or not an index stops the run, and the
   storage is never listed. Files are written first and the index last,
   so the index never names a file the storage lacks. The credential is
   a write-only key in the secrets `RELEASES_ACCESS_KEY_ID` and
   `RELEASES_SECRET_ACCESS_KEY` of the GitHub environment `releases`,
   which only `v*` tags may use; it is in the environment of the upload
   step alone, and the script stops, before sending, while either is
   unset. A version already listed is merged per product, since garam
   and mvmd upload under one version. `mvmd` uploads its own packages
   from its repository. A short-lived OIDC credential may replace the
   key later with the same layout.
3. **The index is the release list API.** Each entry holds version,
   pre-release flag, date and files (name, product, kind, size,
   sha256, signature name). The site serves it at `/releases` with each
   file's address added, and answers 503 while the storage is unset or
   unreadable, so a script does not take an empty list for no release.
4. **`/download` shows it.** The page lists releases, each file with
   its checksum and signature, the signing key's fingerprint
   (`site.signingKeyFingerprint`) and the commands that check a download.
   With no fingerprint configured it links garamsh/mvmd#952, which
   publishes it, and shows no value.
5. **Packages declare the license `Proprietary`**, not an SPDX
   identifier of an open license and not `LicenseRef-Proprietary`.

## Consequences

- A release needs the storage, the `releases` environment with its two
  secrets (names that must match what #2554 posts) and a fingerprint,
  none of which this change creates; until they exist the `packages` job fails and the
  page says no release is published.
- Signing is a separate step (#863); the index records a `.sig` beside a
  package when one exists and none otherwise.
- The index is read and rewritten by one job per tag, so two tags
  pushed together can lose one entry.
- A published file is never replaced, so a run that stopped between two
  files cannot be re-run for the same version: the next version is the
  repair, as ADR-0039 §Consequences says of the images.
