# ADR 0322: Release packages are signed with the garam packages key, a release without the secret ships nothing, and key rotation issues a new subkey under the same primary

> Status: accepted
> Date: 2026-12-15

Drafted for #2922, under the signing key created 2026-12-14
(garamsh/mvmd#952): every package a release publishes is signed
with it, and garam.sh's download page shows its fingerprint. It
carries out the signing that
[ADR-0231](./0231-releases-are-published-on-garam-sh-from-a-release-storage-that-ci-writes-and-the-site-lists.md)
decision 4 presumes.

## Context

- **What stands.** [ADR-0231](./0231-releases-are-published-on-garam-sh-from-a-release-storage-that-ci-writes-and-the-site-lists.md)
  decision 4 has `/download` list each release with its checksum and
  signature, the signing key's fingerprint from
  `site.signingKeyFingerprint` and the commands that check a download.
  [ADR-0305](./0305-the-release-storage-s3-endpoint-bucket-and-public-address-are-repository-variables-and-the-workflow-writes-none.md)
  puts the storage's address in repository variables. Neither wrote a
  signature: `release.yml`'s `packages` job built and uploaded
  unsigned packages, and the index recorded a `.sig` only when one
  happened to exist.
- **The key.** The MVMD lead created a dedicated OpenPGP key on the
  PC that holds private keys (garamsh/mvmd#952): an Ed25519 primary
  `316A510DE4AEFE154CBD340202891D015243F346` that certifies, a
  signing subkey `487AF5FE59CF3F3F89FF866665A16667D52DB8B2` that
  expires 2028-12-13, UID `garam packages <packages@garam.sh>`. mvmd
  already signs its packages with it. The subkey, armored, is the
  garam `releases` environment's secret `PACKAGES_SIGNING_KEY`; the
  public key is published at https://dl.garam.sh/signing-key.asc.
- **What nfpm signs.** nfpm v2.49.0 signs the `.deb` with a
  `_gpgorigin` member and the `.rpm` with a header signature, from
  `signature.key_file`; it has no Arch signing, so the Arch package
  needs a detached `.sig` the workflow makes with gpg.

## Decision

The `packages` job signs each of the three packages with the garam
packages key and publishes the signature beside the package: the
`.deb` carries a `_gpgorigin` member, the `.rpm` a header signature,
the Arch package a detached `.sig` the index already records. The
secret is required: the job fails before it builds or uploads
anything while `PACKAGES_SIGNING_KEY` is unset, so a release without
the key ships nothing. The secret reaches only a file in the runner's
temp directory, a path exported for nfpm and the Arch step; it is
never printed and written nowhere else. The Arch `.sig` is made in a
fresh keyring in that directory and verified against a second
keyring holding the public key alone before anything is published.
Local and pull-request builds stay unsigned: nfpm signs only when a
key file is configured, and only this job configures one.

The fingerprint the page shows is the primary's, read from
`site.signingKeyFingerprint`; the chart defaults it to the published
key's, so the page shows it out of the box, and the per-format check
commands it shows, in English and Korean, are decision 4's.

Rotation revokes the signing subkey with the primary and issues a
new subkey under the same primary, on the PC that holds the private
key; the updated public key is republished at the same URL. The
published fingerprint is the primary's, so a subkey rotation changes
nothing the site shows, and signatures made before it keep
verifying, with a revocation warning, against a post-revocation
keyring.

## Consequences

- Every release is signed, and a release without the secret fails
  before it builds, so an unsigned package never reaches dl.garam.sh.
  The `packages` job runs only on a `v*` tag, so the signing path is
  exercised on a tag run and on no pull request.
- Local `make package` and pull-request CI builds stay unsigned; the
  read-back in `make package` works the same on signed and unsigned
  files. macOS and Windows packages are a separate decision (#2917);
  this covers the `garam` bundle's deb, rpm and Arch.
- The chart's default means the download page shows the fingerprint
  and check commands out of the box; a deployment overrides
  `site.signingKeyFingerprint` only to sign with a different key.
- A compromised or expired signing subkey is rotated without changing
  what the site shows: the primary's fingerprint is unchanged, the
  new public key is republished at the same URL, and old signatures
  still verify, with a revocation warning.

## Signs the decision was wrong

- A package published on dl.garam.sh fails the download page's check
  commands against the published key: the deb's `gpg --verify` of its
  `_gpgorigin`, the rpm's `rpm -K`, the Arch `gpg --verify` of its
  `.sig`.
- A tag run publishes packages while `PACKAGES_SIGNING_KEY` was
  unset, i.e. the fail-before-build check did not fire and an
  unsigned package reached the storage.
- The download page shows a fingerprint the package signatures do
  not verify against, or one that changes on a subkey rotation,
  which would mean the published value is not the primary's.
- A rotation forces a change to the site's configured fingerprint or
  to the chart, rather than only a republished public key.