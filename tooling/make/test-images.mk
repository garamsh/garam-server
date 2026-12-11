# The base images the package-install tests run in, named once so the
# registry a pull comes from is one line. They are Docker's official
# images, by the digests Docker Hub has, pulled from Google's mirror
# for the reason deploy/local/Dockerfile states: Docker Hub refuses
# anonymous pulls past a per-address limit a CI runner shares (#1337),
# and ECR Public caps anonymous callers across the addresses hosted
# runners share (#1532), so #1534 moved every image base to
# mirror.gcr.io by the same digests. Dependabot reads no Makefile, so
# no bot proposes a bump of these and no scheduled review is named:
# they are the PM's to move (AGENTS.md §Roles).
TEST_IMAGE_REGISTRY ?= mirror.gcr.io/library

ARCH_TEST_IMAGE := $(TEST_IMAGE_REGISTRY)/archlinux:base@sha256:7ce4d7b3fadf988721f261c0905557907eaa30f6edc3ada279b0515cdfe567bc
DEBIAN_TEST_IMAGE := $(TEST_IMAGE_REGISTRY)/debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
FEDORA_TEST_IMAGE := $(TEST_IMAGE_REGISTRY)/fedora:44@sha256:15da97ed9aa94dd3d92c3925eb89520f6c80e07ea7ee24cba848d1f8b6912b3e
