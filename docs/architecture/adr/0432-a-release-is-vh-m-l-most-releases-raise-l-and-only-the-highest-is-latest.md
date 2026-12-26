# ADR 0432: A release is `vH.M.L`, most releases raise `L`, and only the highest is latest

> Status: accepted; built in `tooling/release-version.sh`,
> `tooling/image-build.sh` and `.github/workflows/release.yml`
> Date: 2026-12-26

It supersedes
[ADR-0397](./0397-after-launch-a-release-is-v0-1-n-and-only-the-highest-is-latest.md),
whose decisions 2 and 3 it keeps for every release number.

## Context

ADR-0397 holds a release to `v0.1.N` and leaves a second minor line to a
later decision. A change that moves to `0.2.0` cannot be released, nor
rehearsed as `v0.2.0-dev.1`, while every other tag is refused.

## Decision

1. **A release is `vH.M.L`, and before it `vH.M.L-dev.N` or
   `vH.M.L-rc.N`.** H, M and L are zero or a positive integer and N a
   positive one, none with a leading zero. Every other tag publishes
   nothing.
2. **Most releases raise L.** A new feature is L, and so is a change to
   one part's compatibility that its callers have to follow. M is raised
   only for a decisive, broad change to the product's direction or
   structure, and L starts at 0 with it. H is raised where what exists
   is replaced altogether. Where it is unclear, it is L. A person picks
   the number; no program judges it.
3. **Only the highest `vH.M.L` is latest,** the three numbers compared
   as numbers. A `-dev.N` or `-rc.N` release is a pre-release and not
   latest.
4. **`X.Y.Z-dev.*` and `X.Y.Z-rc.*` are reserved to releases,** for
   every number, so `tooling/image-build.sh` refuses them for a
   development build.

Tags already placed stay as they are.

## Consequences

- A development build tagged `0.2.0-dev.1` is refused; another
  identifier, such as `0.2.0-wip.1`, is taken.
- A mistyped tag in one of the forms publishes a name the registry
  keeps, where ADR-0397 refused it.
- The forms are read from the tagged commit, so a tag placed on a commit
  without this change publishes nothing.

## Rejected alternatives

- **Opening `0.2.N` alone.** The next minor line would be refused the
  same way and need the same change.
