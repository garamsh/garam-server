# The repository's entry points over every module (#1661). Each module
# keeps its own Makefile answering the same verbs —
# `make -C platform-web e2e`, `make -C site-web e2e`,
# `make -C platform integration` — and this file runs a verb in every
# module defining it, picks the modules a change can affect, and holds
# the few tasks that span modules: the release images and the
# repository's own utilities.

include tooling/make/stack.mk

# The modules, in the order tooling/ci/modules lists them, and the
# ones whose Makefile defines a verb. A module leaves out a verb it has
# no use for rather than defining an empty one.
MODULE_TABLE := $(shell sed 's/\#.*//' tooling/ci/modules | awk 'NF {print $$1}')
MODULES := $(MODULE_TABLE)
modules-with = $(strip $(foreach m,$(MODULES),$(if $(shell grep -q '^$(1):' $(m)/Makefile && echo y),$(m))))

# Every verb a module answers, run in each module defining it, in table
# order, each whatever the ones before it answered. `ci` is the whole
# set: every module's fast gate, Docker-free. MODULES='a b' narrows a
# verb to those, as ci.yml's jobs do.
# `stack-up` brings up what each module's suites need and `suites` runs
# them; `shards-check` checks what the suites run in shards covered;
# `install` installs every web package from its lockfile.
VERBS := ci install format lint test build gen check-gen stack-up suites integration shards-check

.PHONY: $(VERBS) affected e2e web-e2e db-up db-down db-prune backend-up
.PHONY: template-diff search image-build web-image-e2e site-image-e2e policy-image-e2e codehub-e2e test-image test-image-e2e
.PHONY: image-check image-save image-load

$(VERBS):
	@test -z '$(filter-out $(MODULE_TABLE),$(MODULES))' || { echo '$@: tooling/ci/modules lists no $(filter-out $(MODULE_TABLE),$(MODULES))' >&2; exit 1; }
	@test -n '$(call modules-with,$@)' || { echo '$@: no module defines it — tooling/ci/modules or a module Makefile is misread'; exit 1; }
	@echo '$@: $(words $(call modules-with,$@)) modules — $(call modules-with,$@)'
	@failed=; for m in $(call modules-with,$@); do \
		echo "$@: $$m"; $(MAKE) --no-print-directory -C $$m $@ || failed="$$failed $$m"; \
	done; test -z "$$failed" || { echo "$@: failed in$$failed" >&2; exit 1; }

# affected prints the modules a change since BASE can affect, each with
# its reason; tooling/ci/affected.sh states how it chooses. CI runs the
# same script to pick its jobs.
affected:
	@test -n '$(BASE)' || { echo 'affected: name the base, as make affected BASE=origin/dev' >&2; exit 1; }
	@tooling/ci/affected.sh '$(BASE)'

# The names these were run by before each module had its own Makefile,
# kept while CI's goal commands and the documents use them: the
# platform's binary suite, and the browser suites. `web-e2e` was the
# one web app's and is now both of the apps it split into (ADR-0131),
# the console's and the site's.
e2e:
	@$(MAKE) --no-print-directory -C platform e2e

web-e2e:
	@$(MAKE) --no-print-directory -C platform-web e2e
	@$(MAKE) --no-print-directory -C site-web e2e

# The stack's verbs, which deploy/local/Makefile holds.
db-up db-down db-prune backend-up:
	@$(MAKE) --no-print-directory -C deploy/local $@

# The template commit this repository has taken every improvement from,
# up to. Nothing can derive it, since an adapted file differs from the
# template by design, so the pull request that takes template content
# moves it in a diff a reviewer reads (#775, #777).
TEMPLATE_SYNCED := 3d0c87aaf8d363fc304df45a588928febc97097a

template-diff:
	@TEMPLATE_SYNCED='$(TEMPLATE_SYNCED)' tooling/template-diff.sh

# Q reaches awk through the environment and never through the command
# text, so a phrase holding a quote is searched for rather than run.
export SEARCH_Q = $(Q)

search:
	@tooling/search.sh

# image-build builds the four images a release publishes, each from
# what .github/workflows/release.yml says it is built from; nothing else
# builds one (#760, #850). IMAGE_REGISTRY makes it a development build
# of the same repositories in that registry, tagged IMAGE_TAG or HEAD's
# first twelve hex digits (ADR-0071, ADR-0134); the script refuses any
# other tag and pushes nothing. IMAGE_ONLY names the one repository to
# build for, and IMAGE_BUILD_CACHE, gha or gha-write, the layer cache a
# CI run holds.
IMAGE_BUILD_ARGS = $(if $(IMAGE_REGISTRY),--registry '$(IMAGE_REGISTRY)') $(if $(IMAGE_TAG),--tag '$(IMAGE_TAG)') $(if $(IMAGE_ONLY),--only '$(IMAGE_ONLY)') $(if $(IMAGE_BUILD_CACHE),--cache '$(IMAGE_BUILD_CACHE)')

image-build:
	tooling/image-build.sh $(IMAGE_BUILD_ARGS)

# What image-build tagged one repository's image, asked of the script
# that tags it, so a tag rule in release.yml cannot leave this naming an
# image an earlier run built (#870). Every image builds from the root,
# so each is told apart by its repository. A release that builds none
# into the repository stops the recipe reading this.
image_ref = $(or $(shell tooling/image-build.sh --names $(IMAGE_BUILD_ARGS) | awk '$$2 ~ /\/$(1):/ { print $$2 }'),$(error .github/workflows/release.yml builds no image into garam/$(1)))

# Each check's subject is the image image-build produced, the one a
# release publishes, rather than the app. GARAM_WEB_IMAGE
# names one to check instead, which is how an image
# pulled from the registry by digest is verified, and then nothing is built here.
# Named in one `make` call they share one image-build.
#
# web-image-e2e and site-image-e2e: the standalone server starts,
# answers both probes and reaches `/api/*` at the address it is given
# when it starts.
web-image-e2e: $(if $(GARAM_WEB_IMAGE),,image-build)
	GARAM_WEB_IMAGE='$(or $(GARAM_WEB_IMAGE),$(call image_ref,console))' platform/tests/image/web.sh

site-image-e2e: $(if $(GARAM_WEB_IMAGE),,image-build)
	APP=site-web GARAM_WEB_IMAGE='$(or $(GARAM_WEB_IMAGE),$(call image_ref,site))' platform/tests/image/web.sh

# policy-image-e2e: what its script states. POLICY_IMAGE names an image
# to check instead, and then nothing is built here.
policy-image-e2e: $(if $(POLICY_IMAGE),,image-build)
	POLICY_IMAGE='$(or $(POLICY_IMAGE),$(call image_ref,policy))' tooling/$@.sh

# codehub-e2e: what its script states. It builds the stack's images
# itself, from this checkout, under a compose project of its own.
codehub-e2e:
	tooling/$@.sh

# test-image builds the test image another repository's CI copies
# garam, testprincipal and the migrations out of (ADR-0092), tagged
# with HEAD's full hash under TEST_IMAGE_REPOSITORY; the script refuses
# a working tree that differs from HEAD. test-image-e2e checks it as
# that consumer reads it. Both need Docker, so neither is in `ci`;
# .github/workflows/ci.yml runs test-image-e2e on pull requests.
TEST_IMAGE_REPOSITORY ?= garam-test

test-image:
	IMAGE_BUILD_CACHE='$(IMAGE_BUILD_CACHE)' tooling/image-test.sh '$(TEST_IMAGE_REPOSITORY)'

test-image-e2e: test-image
	platform/tests/image/test-image.sh '$(TEST_IMAGE_REPOSITORY):$(shell git rev-parse HEAD)'

# image-check builds the one image IMAGE names below and runs its check,
# which for the server's is the suites that run it in the stack. CI
# builds every one named here (tooling/ci/affected.sh). image-save writes that image into IMAGE_DIR, and image-load
# puts every image there in the local store, where STACK_PREBUILT reads
# them (tooling/make/stack.mk).
IMAGE_CHECK_server := image-build IMAGE_ONLY=garam/server
IMAGE_CHECK_policy := policy-image-e2e IMAGE_ONLY=garam/policy
IMAGE_CHECK_console := web-image-e2e IMAGE_ONLY=garam/console
IMAGE_CHECK_site := site-image-e2e IMAGE_ONLY=garam/site
IMAGE_CHECK_test := test-image-e2e
IMAGE_DIR ?= .images

image-check:
	@test -n '$(IMAGE_CHECK_$(IMAGE))' || { echo "image-check: IMAGE is '$(IMAGE)', which no IMAGE_CHECK_<image> names" >&2; exit 1; }
	@$(MAKE) --no-print-directory $(IMAGE_CHECK_$(IMAGE))

# `image-check` for each of IMAGES, going on past one that fails and
# naming those that failed, so one job's images answer apart.
images-check:
	@test -n '$(IMAGES)' || { echo 'images-check: IMAGES names no image' >&2; exit 1; }
	@failed=''; for image in $(IMAGES); do \
		echo "images-check: $$image"; \
		$(MAKE) --no-print-directory image-check IMAGE="$$image" || failed="$$failed $$image"; \
	done; \
	test -z "$$failed" || { echo "images-check: failed:$$failed" >&2; exit 1; }; \
	echo 'images-check: passed: $(IMAGES)'

# `image-save` for each of IMAGES a stack runs: no suite runs the test
# image.
images-save:
	@set -e; for image in $(filter-out test,$(IMAGES)); do $(MAKE) --no-print-directory image-save IMAGE="$$image"; done

image-save:
	@mkdir -p '$(IMAGE_DIR)'
	docker save 'garam/$(IMAGE):ci' -o '$(IMAGE_DIR)/$(IMAGE).tar'

image-load:
	@set -e; n=0; for f in '$(IMAGE_DIR)'/*.tar; do test -f "$$f" || continue; docker load -i "$$f"; n=$$((n + 1)); done; \
		test "$$n" -gt 0 || { echo 'image-load: no image in $(IMAGE_DIR)' >&2; exit 1; }; echo "image-load: $$n images"
