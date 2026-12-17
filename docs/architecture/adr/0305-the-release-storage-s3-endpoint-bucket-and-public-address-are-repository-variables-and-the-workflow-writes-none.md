# ADR 0305: the release storage's endpoint, bucket and public address are repository variables, and the workflow writes none

> Status: accepted
> Date: 2026-12-14

Drafted for the first-release deploy path (the first-release plan of
2026-12-14, item 118). 0305 follows 0304, which an open pull request
holds.

## Context

- **What stands.** [ADR-0232](./0232-images-and-charts-are-published-to-the-oci-registry-the-deployment-configures-and-no-address-or-cloud-account-is-written-in-the-repository.md)
  puts the registry's address in the variable `OCI_REGISTRY` and writes
  none in the repository. [ADR-0231](./0231-releases-are-published-on-garam-sh-from-a-release-storage-that-ci-writes-and-the-site-lists.md)
  names the release storage's endpoint, bucket and public address, and
  `release.yml`'s `packages` job wrote them as literals
  (`https://s3.garam.sh`, `releases`, `https://dl.garam.sh`).
- **The divergence.** The same release run took one store's address from
  configuration and the other's from the workflow, so moving the release
  storage meant a commit where moving the registry meant a variable.

## Decision

The `packages` job reads `RELEASES_ENDPOINT`, `RELEASES_BUCKET` and
`RELEASES_PUBLIC` from the repository variables of the same names.
`tooling/release-publish.sh` already stops, naming the variable, before
it sends anything while one is unset, so a repository without them
publishes no package and says which is missing. The two secrets stay as
[ADR-0231](./0231-releases-are-published-on-garam-sh-from-a-release-storage-that-ci-writes-and-the-site-lists.md)
decision 2 and [ADR-0242](./0242-a-release-upload-sends-a-large-file-as-multipart-and-marks-each-object-with-its-cache-lifetime.md)
set them. Nothing else of those decisions changes.

## Consequences

- The three variables must exist before the next `v*` tag, with the
  values aurora serves: `https://s3.garam.sh`, `releases` and
  `https://dl.garam.sh`. None is created by this change.
- Another S3-compatible store replaces the release storage by changing
  the three variables and the two secrets.
