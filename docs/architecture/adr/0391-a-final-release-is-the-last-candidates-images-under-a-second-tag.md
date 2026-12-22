# ADR 0391: A final release is the last candidate's images under a second tag

> Status: proposed; nothing here is built
> Date: 2026-12-22

Append-only: once merged, the body below is not rewritten. A fact
later found wrong is corrected in an appended note, not edited out; a
revised decision is a new ADR that supersedes this one.

Drafted for garamsh/garam-server#106. It would supersede in part
[ADR-0039](./0039-a-version-tag-publishes-both-images-to-the-accounts-registry.md)
(§Decision, "One commit produces both images under one version"), for a
final release alone, and leave
[ADR-0157](./0157-until-launch-a-release-is-v0-1-0-dev-n-or-v0-1-0-rc-n-and-no-development-build-takes-those-tags.md)'s
tag forms as they are. The repository is read at
`107eea93166fc7f047d03816529bf5aa4c72c3fd`.

## Context

- **A final release builds again what its candidate was checked as.**
  `release.yml` builds four images for every tag. The base images are
  pinned by digest, and the version label alone still gives the final
  images other digests, so nothing shows that they are the ones the
  rehearsal ran.
- **The build is what a release waits for.** In the `v0.1.0` run
  (51070924797) the `images` job took 813 s, 686 s of it the four
  builds, 476 s for the policy image alone. Pushing took 38 s and
  signing 44 s. The five releases before it took 565 to 902 s.
- **The version is in the image, and nothing reads it there.** Each
  Dockerfile ends by writing `IMAGE_VERSION` to
  `org.opencontainers.image.version`. A label is part of the image's
  config, so two versions of one commit have two digests. No Go, Rust
  or TypeScript source, chart template or script reads that label or
  shows a version from it. `org.opencontainers.image.revision` is the
  same for a candidate and a final release at one commit.
- **Signature and provenance belong to a digest, not to a tag.**
  BuildKit's provenance and SBOM are manifests inside the image index,
  and cosign signs the index's digest. Another tag on that digest
  carries all three; any change to a label gives a new digest that
  carries none.
- **`v0.1.0` could not have been promoted.** It is one commit past
  `v0.1.0-rc.2` (#197), so its images hold code no candidate did.

## Decision

1. **A final release whose tag names the commit of its newest candidate
   builds nothing.** The run reads the candidate's four digests from
   the registry and copies each index to the final tag in the same
   repository. The digest is the candidate's.
2. **A final tag on any other commit is refused,** before anything is
   written, naming the candidate and both commits. Cutting a candidate
   at that commit is the remedy. `-dev.N` and `-rc.N` releases build as
   they do today.
3. **The image stops carrying a version.** The `version` label and the
   `IMAGE_VERSION` argument go; `revision` stays and says which commit
   the image is. The tag, the GitHub release and the chart's
   `appVersion` say which release it is. A label left in place would
   have a final image call itself a candidate.
4. **The candidate's signature is verified before the copy, the commit
   in it included, and the final run adds its own.** The run checks that
   each digest is signed by `release.yml` at the candidate's tag, and
   that the source commit in the signing certificate is the commit the
   final tag names (`cosign verify` with
   `--certificate-github-workflow-sha`). It refuses to promote a digest
   that fails either. Reading the candidate's tag in git is not enough: a
   tag moved after its run names one commit while the registry, whose
   tags do not move, holds the images of another. It then signs the same
   digest, so the certificate of the second signature names the final
   tag. Provenance is the candidate's and names the run that built the
   image, which is true.
5. **A digest is promoted only with a record that it passed its image
   checks.** `release.yml` runs none today, and a signature says who
   built an image and not that it works. A candidate's run therefore
   checks each image by the digest it pushed, with the checks
   `make image-check` runs on a pull request, and attests the result to
   that digest (`cosign attest`) under the same identity. An image that
   fails gets no attestation and fails the run. The final run verifies
   the attestation on each digest, by the identity and the commit of
   decision 4, and refuses a digest without one.
6. **The chart is still published under the final version.** It names
   the images by that version, and packaging it builds no image.

## Consequences

- **What is released is what was rehearsed,** byte for byte.
- **A moved tag promotes nothing.** With a candidate built at A and its
  tag moved to B, a final tag at B finds signatures that name A and is
  refused. A new candidate is the remedy.
- **A candidate's run grows by its image checks,** and `make
  image-check`, which builds what it checks, needs a form that takes a
  pushed digest. The server image's check is its build alone, so it
  needs one that starts the image before an attestation of it says
  anything.
- **A candidate cut before this is built cannot be promoted,** since it
  carries no attestation.
- **A final release loses about eleven of its thirteen minutes** in the
  `images` job, read off the `v0.1.0` run's steps: its four builds are
  gone and its push and signing stay.
- **A late fix costs a candidate.** The one-commit step from
  `v0.1.0-rc.2` to `v0.1.0` becomes an `rc.3` first.
- **`docker image inspect` no longer answers which version an image
  is.** It answers the commit, which a git tag maps to a release.
- **A verifier pinning the final tag's identity keeps working,** and
  one pinning the candidate's accepts the same image.
- **Three things must be tried on the release registry before this is
  built,** since the repositories are immutable and a failure half way
  costs a version: that it accepts a second tag on an existing digest,
  that it accepts a second signature on one, and that it accepts an
  attestation beside a signature. cosign falls back to
  writing a `sha256-<digest>` tag where a registry has no referrers
  API, and an immutable repository refuses to move that tag.
- **ADR-0157's guard still accepts three forms.** The change that
  widens it to the releases after `v0.1.0` is what gives this a final
  tag to act on.

## Signs the decision was wrong

- Final releases keep being refused because their commit is no
  candidate's, and candidates are cut only to satisfy the check.
- Someone holding an image and no tag needs its version, and the
  commit does not answer them.
- A verifier rejects a final image because its provenance names a
  candidate's run.

## Rejected alternatives

- **Keeping the label and rewriting it at promotion.** It changes the
  digest, so the candidate's signature and provenance no longer cover
  the image, and the final run would attest to bytes it did not build.
- **Keeping the label at the candidate's value.** It saves an edit and
  has every final image state a version that is not its own.
- **Writing the final version into the candidate.** Each candidate
  would claim to be the release, the refused ones included.
- **Taking the pull request's image checks as the record.** They ran on
  other builds of the commit, whose digests differ from the candidate's.
- **Taking the rehearsal's result as the record.** It says more, and it
  is made by people outside `release.yml`, so no signed statement ties
  it to a digest. Whoever cuts the final tag still decides on it.
- **Rebuilding from a layer cache.** It is quicker than today and
  still a second build with its own digest, and it has a release read
  a cache that other workflows write.
