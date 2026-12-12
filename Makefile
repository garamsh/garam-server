# The repository's entry points over every module (#1661). Each module
# keeps its own Makefile answering the same verbs —
# `make -C platform-web e2e`, `make -C cowork-web e2e`,
# `make -C platform integration` — and this file runs a verb in every
# module defining it, picks the modules a change can affect, and holds
# the few tasks that span modules: the release images and the
# repository's own utilities.

include tooling/make/stack.mk
include tooling/make/test-images.mk

# The modules, in the order tooling/ci/modules lists them, and the
# ones whose Makefile defines a verb. A module leaves out a verb it has
# no use for rather than defining an empty one.
MODULES := $(shell sed 's/\#.*//' tooling/ci/modules | awk 'NF {print $$1}')
modules-with = $(strip $(foreach m,$(MODULES),$(if $(shell grep -q '^$(1):' $(m)/Makefile && echo y),$(m))))

# Every verb a module answers, run in each module defining it, in table
# order. `ci` is the whole set: every module's fast gate, Docker-free.
# `stack-up` brings up what each module's suites need and `suites` runs
# them; `install` installs every web package from its lockfile.
VERBS := ci install format lint test build gen check-gen stack-up suites integration

.PHONY: $(VERBS) affected e2e web-e2e cowork-web-e2e db-up db-down db-prune backend-up
.PHONY: template-diff search image-build web-image-e2e site-image-e2e cowork-image-e2e cowork-web-image-e2e policy-image-e2e codehub-e2e test-image test-image-e2e test-image-push test-image-pin
.PHONY: bundle-deps package-files package-arch package test-package-arch separate-packages test-packages

$(VERBS):
	@test -n '$(call modules-with,$@)' || { echo '$@: no module defines it — tooling/ci/modules or a module Makefile is misread'; exit 1; }
	@echo '$@: $(words $(call modules-with,$@)) modules — $(call modules-with,$@)'
	@set -e; for m in $(call modules-with,$@); do $(MAKE) --no-print-directory -C $$m $@; done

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

cowork-web-e2e:
	@$(MAKE) --no-print-directory -C cowork-web e2e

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

# image-build builds the six images a release publishes, each from
# what .github/workflows/release.yml says it is built from; nothing else
# builds one (#760, #850). IMAGE_REGISTRY makes it a development build
# of the same repositories in that registry, tagged IMAGE_TAG or HEAD's
# first twelve hex digits (ADR-0071, ADR-0134); the script refuses any
# other tag and pushes nothing.
IMAGE_BUILD_ARGS = $(if $(IMAGE_REGISTRY),--registry '$(IMAGE_REGISTRY)') $(if $(IMAGE_TAG),--tag '$(IMAGE_TAG)') $(if $(IMAGE_BUILD_CACHE),--cache '$(IMAGE_BUILD_CACHE)')

image-build:
	tooling/image-build.sh $(IMAGE_BUILD_ARGS)

# What image-build tagged one repository's image, asked of the script
# that tags it, so a tag rule in release.yml cannot leave this naming an
# image an earlier run built (#870). Every image builds from the root,
# so each is told apart by its repository. A release that builds none
# into the repository stops the recipe reading this.
image_ref = $(or $(shell tooling/image-build.sh --names $(IMAGE_BUILD_ARGS) | awk '$$2 ~ /\/$(1):/ { print $$2 }'),$(error .github/workflows/release.yml builds no image into garam/$(1)))

# Each check's subject is the image image-build produced, the one a
# release publishes, rather than the app. GARAM_WEB_IMAGE, COWORK_IMAGE
# or COWORK_WEB_IMAGE names one to check instead, which is how an image
# pulled from the registry by digest is verified, and then nothing is built here.
# Named in one `make` call, as images.yml names them, they share one
# image-build.
#
# web-image-e2e and site-image-e2e: the standalone server starts,
# answers both probes and reaches `/api/*` at the address it is given
# when it starts.
web-image-e2e: $(if $(GARAM_WEB_IMAGE),,image-build)
	GARAM_WEB_IMAGE='$(or $(GARAM_WEB_IMAGE),$(call image_ref,console))' platform/tests/image/web.sh

site-image-e2e: $(if $(GARAM_WEB_IMAGE),,image-build)
	APP=site-web GARAM_WEB_IMAGE='$(or $(GARAM_WEB_IMAGE),$(call image_ref,site))' platform/tests/image/web.sh

# cowork-image-e2e and cowork-web-image-e2e: what each script states.
cowork-image-e2e: $(if $(COWORK_IMAGE),,image-build)
	COWORK_IMAGE='$(or $(COWORK_IMAGE),$(call image_ref,cowork))' tooling/$@.sh

cowork-web-image-e2e: $(if $(COWORK_WEB_IMAGE),,image-build)
	COWORK_WEB_IMAGE='$(or $(COWORK_WEB_IMAGE),$(call image_ref,cowork-web))' tooling/$@.sh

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
# .github/workflows/images.yml runs test-image-e2e on pull requests.
TEST_IMAGE_REPOSITORY ?= garam-test

test-image:
	tooling/image-test.sh '$(TEST_IMAGE_REPOSITORY)'

test-image-e2e: test-image
	platform/tests/image/test-image.sh '$(TEST_IMAGE_REPOSITORY):$(shell git rev-parse HEAD)'

# An operator pushes the test image to the configured OCI registry
# (OCI_REGISTRY) and moves a consumer's pin, logged in with docker
# login (ADR-0093), so neither target is in
# `ci`. test-image-push checks HEAD as test-image-e2e does and pushes it
# under its first twelve hex digits (ADR-0071); test-image-pin moves
# `pinned-$(CONSUMER)` to the image of $(COMMIT). Both scripts hold the
# repository, so no make variable can redirect them.
test-image-push:
	tooling/image-test-push.sh

test-image-pin:
	tooling/image-test-pin.sh '$(COMMIT)' '$(CONSUMER)'

# The one install (ADR-0217): `make package` builds the `garam` package
# carrying the desktop app, garam's host connector and garam-bot's
# daemon together, into packaging/out/dist/. The three separate
# packages stay for headless installs, and the bundle replaces them. It
# is no part of `ci`: the bundle-package job of .github/workflows/ci.yml
# runs it and test-package-arch in one invocation so the build runs
# once. Nothing uploads what it builds.
#
# The daemon's files build from the in-tree module under bot/: cmd/garam-bot
# and cmd/claude-adapter, the host sandbox's entrypoint, are built
# there and its packaging/ is staged beside the binaries.
#
# No bot proposes a bump of nfpm and no scheduled review is named, so it
# is the PM's to move (garam-desktop/Makefile). The Arch, Debian and
# Fedora test images are in tooling/make/test-images.mk, which records
# the same for them.
VERSION ?= 0.0.0-dev
BUNDLE_OUT := packaging/out
BUNDLE_DIST := $(BUNDLE_OUT)/dist
BUNDLE_FILES := $(BUNDLE_OUT)/files
BUNDLE_DAEMON := $(BUNDLE_OUT)/garam-bot
NFPM := go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.0

# What the bundle needs beyond the three modules' own builds: the
# desktop's system libraries, and rpm and bsdtar to read the built
# packages back.
BUNDLE_PACKAGES := rpm file libarchive-tools

bundle-deps:
	@$(MAKE) --no-print-directory -C garam-desktop system-deps
	@if test -n "$$CI"; then \
		sudo apt-get install -y -qq $(BUNDLE_PACKAGES) && echo 'bundle-deps: installed $(BUNDLE_PACKAGES)'; \
	else \
		echo 'bundle-deps: needs $(BUNDLE_PACKAGES), not checked outside CI'; \
	fi

package-files: bundle-deps
	chmod -R u+w $(BUNDLE_OUT) 2>/dev/null || true
	rm -rf $(BUNDLE_OUT)
	mkdir -p $(BUNDLE_DIST) $(BUNDLE_FILES)/usr/bin $(BUNDLE_FILES)/usr/lib/garam-bot \
		$(BUNDLE_FILES)/usr/share/applications \
		$(BUNDLE_FILES)/usr/share/icons/hicolor/scalable/apps
	@$(MAKE) --no-print-directory -C garam-desktop/frontend install build
	cd garam-desktop && go build -tags production -trimpath -buildvcs=false -ldflags='-w -s -X github.com/garamsh/garam/garam-desktop/internal/app.Version=$(VERSION)' -o $(CURDIR)/$(BUNDLE_FILES)/usr/bin/garam-desktop ./cmd/garam-desktop
	cp garam-desktop/packaging/garam-desktop.desktop $(BUNDLE_FILES)/usr/share/applications/garam-desktop.desktop
	cp site-web/src/app/icon.svg $(BUNDLE_FILES)/usr/share/icons/hicolor/scalable/apps/garam-desktop.svg
	cd connector && CGO_ENABLED=0 GOOS=linux go build -trimpath -buildvcs=false -ldflags='-w -s -X main.version=$(VERSION)' -o $(CURDIR)/$(BUNDLE_FILES)/usr/bin/garam-connector ./cmd/host
	cd bot && CGO_ENABLED=0 GOOS=linux go build -buildvcs=false -trimpath -ldflags='-s -w' -o $(CURDIR)/$(BUNDLE_FILES)/usr/bin/garam-bot ./cmd/garam-bot
	cd bot && CGO_ENABLED=0 GOOS=linux go build -buildvcs=false -trimpath -ldflags='-s -w' -o $(CURDIR)/$(BUNDLE_FILES)/usr/lib/garam-bot/claude-adapter ./cmd/claude-adapter
	cd bot && CGO_ENABLED=0 GOOS=linux go build -buildvcs=false -trimpath -ldflags='-s -w' -o $(CURDIR)/$(BUNDLE_FILES)/usr/lib/garam-bot/acp-adapter ./cmd/acp-adapter
	mkdir -p $(BUNDLE_DAEMON)
	cp -r bot/packaging/. $(BUNDLE_DAEMON)/ && chmod -R u+w $(BUNDLE_DAEMON)

# The Arch package alone, for a PC that has bsdtar and neither dpkg-deb
# nor rpm. `package` builds on it, so CI builds and reads back all three.
# Each artifact is read back: its metadata, and the files it holds.
package-arch: package-files
	VERSION='$(VERSION)' $(NFPM) package --config packaging/nfpm.yaml --packager archlinux --target '$(BUNDLE_DIST)/garam-$(VERSION)-x86_64.pkg.tar.zst'
	bsdtar -xOf '$(BUNDLE_DIST)/garam-$(VERSION)-x86_64.pkg.tar.zst' .PKGINFO
	bsdtar -tf '$(BUNDLE_DIST)/garam-$(VERSION)-x86_64.pkg.tar.zst'
	@echo 'package-arch: $(VERSION)' && ls -l $(BUNDLE_DIST)

package: package-arch
	VERSION='$(VERSION)' $(NFPM) package --config packaging/nfpm.yaml --packager deb --target '$(BUNDLE_DIST)/garam_$(VERSION)_amd64.deb'
	VERSION='$(VERSION)' $(NFPM) package --config packaging/nfpm.yaml --packager rpm --target '$(BUNDLE_DIST)/garam-$(VERSION).x86_64.rpm'
	dpkg-deb --info '$(BUNDLE_DIST)/garam_$(VERSION)_amd64.deb'
	dpkg-deb --contents '$(BUNDLE_DIST)/garam_$(VERSION)_amd64.deb'
	rpm -qp --info --requires --list '$(BUNDLE_DIST)/garam-$(VERSION).x86_64.rpm'
	@echo 'package: $(VERSION)' && ls -l $(BUNDLE_DIST)

# Installs the Arch package in an unprivileged container that runs no
# systemd and runs packaging/test/install-arch.sh there. A privileged
# Arch container, or systemd inside one, crashed this host (sauce,
# 2026-12-08), and neither is needed to install with pacman and read
# the files, the accounts, the units and the removal. It is not part of
# `make ci` either.
test-package-arch: package
	@package=$$(cd $(BUNDLE_DIST) && ls *.pkg.tar.zst); \
	docker run --rm \
		-v '$(CURDIR)/$(BUNDLE_DIST):/packages:ro' -v '$(CURDIR)/packaging/test:/test:ro' \
		$(ARCH_TEST_IMAGE) /test/install-arch.sh "/packages/$$package"

# The three separate packages the bundle replaces, as stand-ins that
# ship one file the bundle also ships: `make test-packages` installs
# them and then the bundle, on Debian and Fedora, so the bundle's
# Replaces and Obsoletes are checked where the defect was (ADR-0217).
SEPARATE := garam-desktop:/usr/bin/garam-desktop garam-connector:/usr/bin/garam-connector garam-bot-daemon:/usr/bin/garam-bot
SEPARATE_DIR := $(BUNDLE_OUT)/separate

separate-packages: package
	rm -rf $(SEPARATE_DIR)
	mkdir -p $(SEPARATE_DIR)
	: > $(SEPARATE_DIR)/dummy
	@for pair in $(SEPARATE); do \
		name=$${pair%%:*}; bin=$${pair#*:}; \
		for format in deb rpm; do \
			NAME=$$name BIN=$$bin VERSION='$(VERSION)' \
				$(NFPM) package --config packaging/test/separate/nfpm.yaml --packager $$format --target $(SEPARATE_DIR)/ || exit $$?; \
		done; \
	done
	@ls -l $(SEPARATE_DIR)

# Installs the bundle's .deb on Debian and .rpm on Fedora, in
# unprivileged containers that run no systemd, over the three stand-in
# packages and then fresh, and checks the replacement and the files. A
# privileged container, or systemd inside one, crashed this host (sauce,
# 2026-12-08); neither is needed to install with dpkg/apt and rpm/dnf
# and read what they wrote. It is not part of `make ci` either.
test-packages: separate-packages
	@deb=$$(cd $(BUNDLE_DIST) && ls *.deb); \
	docker run --rm \
		-v '$(CURDIR)/$(BUNDLE_DIST):/packages:ro' \
		-v '$(CURDIR)/$(SEPARATE_DIR):/separate:ro' \
		-v '$(CURDIR)/packaging/test:/test:ro' \
		$(DEBIAN_TEST_IMAGE) /test/install-deb.sh "/packages/$$deb"
	@rpm=$$(cd $(BUNDLE_DIST) && ls *.rpm); \
	docker run --rm \
		-v '$(CURDIR)/$(BUNDLE_DIST):/packages:ro' \
		-v '$(CURDIR)/$(SEPARATE_DIR):/separate:ro' \
		-v '$(CURDIR)/packaging/test:/test:ro' \
		$(FEDORA_TEST_IMAGE) /test/install-rpm.sh "/packages/$$rpm"
