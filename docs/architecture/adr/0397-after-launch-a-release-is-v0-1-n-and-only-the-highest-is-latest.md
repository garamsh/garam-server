# ADR 0397: After launch a release is `v0.1.N`, and only the highest is latest

> Status: accepted; built in `tooling/release-version.sh`,
> `tooling/image-build.sh` and `.github/workflows/release.yml`
> Date: 2026-12-23

It supersedes in part
[ADR-0157](./0157-until-launch-a-release-is-v0-1-0-dev-n-or-v0-1-0-rc-n-and-no-development-build-takes-those-tags.md)
(§Decision 1, 2, 3 and 4: the three forms and the lines reserved to
them).

## Context

ADR-0157 holds a release to `v0.1.0-dev.N`, `v0.1.0-rc.N` and `v0.1.0`
until launch, and its §Decision 4 leaves the change that follows launch
to widen it. `v0.1.0` is out, so no fix can be released.

## Decision

1. **A release is `v0.1.N`, and before it `v0.1.N-dev.M` or
   `v0.1.N-rc.M`.** N is zero or a positive integer and M a positive
   one, neither with a leading zero. Every other tag, `v0.2.0` among
   them, publishes nothing. A second minor line is a later decision.
2. **Only the highest `v0.1.N` is latest.** A `-dev.M` or `-rc.M`
   release is a pre-release and not latest. A `v0.1.N` is not latest
   where the repository already holds the tag of a higher one, so the
   workflow checks out the tags.
3. **`0.1.N-dev.*` and `0.1.N-rc.*` are reserved to releases,** for
   every N, so `tooling/image-build.sh` refuses them for a development
   build.

## Consequences

- The images and the chart take the release's version as before.
- A development build tagged `0.1.1-dev.1` is refused; another
  identifier, such as `0.1.1-wip.1`, is taken.
- The forms are read from the tagged commit, so a tag placed on a commit
  without this change publishes nothing.

## Rejected alternatives

- **Any `vX.Y.Z`.** A new minor line is a decision about compatibility,
  and the registry is immutable, so a mistyped tag would stay.
