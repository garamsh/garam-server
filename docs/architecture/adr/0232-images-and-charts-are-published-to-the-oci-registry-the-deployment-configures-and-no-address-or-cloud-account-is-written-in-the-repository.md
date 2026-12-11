# ADR 0232: images and charts are published to the OCI registry the deployment configures, and no address or cloud account is written in the repository

> Status: accepted
> Date: 2026-12-12

The owner's decision of 2026-12-12 (sauce, `garamsh/discussions`
discussion 9): external infrastructure such as AWS is not used for now,
and the design must let it change later. The registry that replaces ECR
is an OCI registry inside aurora, which Ian installs; the issue is #2559.

## Context

- **The release workflows were bound to one cloud.** `release.yml`,
  `bot-release.yml` and `operator-release.yml` assumed an AWS role by
  OIDC, logged in to ECR with `aws-actions/amazon-ecr-login`, and read
  each pushed digest with `aws ecr batch-get-image`. The chart's image
  repositories defaulted to an ECR address, `tooling/image-test-*.sh`
  held an account, a region and `aws ecr` calls, and
  `tooling/oidc-subject.sh` existed only to print the subject that
  role's trust policy matched.
- **Nothing in a registry read or push needs a vendor.** A push is
  `docker push` and `helm push oci://`; a digest and a media type are
  read with the standard manifest read, `docker buildx imagetools
  inspect`; a tag is made from a manifest with `docker buildx imagetools
  create`. ECR's own reason for `aws ecr batch-get-image` was that its
  push role could read a manifest and not download a layer
  (garam-bot#960); that is a property of one registry's policy, not of
  OCI.

## Decision

1. **The registry is configuration, in three names.** The repository
   variable `OCI_REGISTRY` is `host` or `host/prefix`, with no scheme,
   credential or trailing slash. The secrets `OCI_REGISTRY_USERNAME` and
   `OCI_REGISTRY_PASSWORD` are the login. Every image is
   `<OCI_REGISTRY>/garam/<name>:<version>` and the chart is
   `<OCI_REGISTRY>/garam/charts/garam:<version>`; bot images are
   `<OCI_REGISTRY>/garam/bot/<name>:<version>`, not `garam-bot/<name>`.
   Moving to
   another registry changes these three values and nothing in the
   repository. The deployed value of `OCI_REGISTRY` is `registry.garam.sh`,
   set by Infra, not by the repository.
2. **A job that pushes declares `environment: releases` and runs on a
   release tag only.** The secrets live in that GitHub environment,
   which only `v*` tags may use, so a branch or a pull request receives
   no credential. `tooling/registry-config.sh` runs first in each such
   job, before any build, and fails naming the missing values.
3. **Login is `docker/login-action`; reads are the standard manifest
   read.** `helm push` uses the login the action leaves in the docker
   config. The pre-push check that a tag is free accepts only an answer
   that says the tag does not exist (`not found`, `manifest unknown`,
   `name unknown`, `404`) and refuses any other failure, so an
   unreachable registry is never read as a free tag.
4. **The chart names no registry.** `image.*.repository` is empty by
   default and required: a deployment sets each to
   `<registry>/garam/<image>`, and an empty one is refused at render.
5. **The local test-image tools take `OCI_REGISTRY` from the
   environment** and the caller's own `docker login`. The one
   repository, `garam/test`, is still held in the script, so no
   argument redirects it. The pin moves with `docker buildx imagetools
   create`.
6. **No AWS-specific code stays.** `tooling/oidc-subject.sh` is
   deleted, and no workflow, script, chart value or Makefile under
   `.github`, `tooling`, `deploy`, `Makefile` or `platform/Makefile`
   names `amazonaws`, `aws-actions` or `aws ecr`.

## Alternatives rejected

- **`crane` or `oras` for reads.** Each is one more binary to pin and
  install on the runner; `docker buildx imagetools` is already used by
  `tooling/image-push.sh` and answers the same question.
- **A per-registry adapter.** Nothing here differs between registries
  that standard OCI does not already cover.

## What it supersedes

ADR-0039's "the account's registry is ECR" and its push role, ADR-0093's
ECR repository, account and `aws` commands, and the registry and role
clauses of garam-bot ADR 0041 as far as `bot-release.yml` and
`operator-release.yml` here apply them. Their other decisions stand.

## Consequences

- A release needs `OCI_REGISTRY`, `OCI_REGISTRY_USERNAME` and
  `OCI_REGISTRY_PASSWORD` set, and the `releases` environment present;
  until Ian posts the values, a release tag fails at
  `registry-config.sh` and publishes nothing.
- Tag immutability, retention and the exception for `pinned-*` tags are
  the registry's own settings, which aurora owns; `make
  test-image-pin` says so when a move is refused.
- `bot-release.yml`'s tags `bot/v*` and `bot/operator/v*` do not match
  an environment rule `v*`, since `*` stops at `/`; the environment's
  tag rule must name them too.
- Existing AWS resources are untouched; deleting them is not part of
  this decision.

## Signs the decision was wrong

- A registry in use needs a vendor call to read a digest that the
  manifest read cannot answer.
- A release publishes under a registry value nobody set on purpose, or
  `registry-config.sh` passes a value the login then refuses.
