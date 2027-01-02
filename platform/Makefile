# platform — the Go module behind the api and machine processes
# (ADR-0125). Its verbs are every module's (#1661); `make -C platform
# ci` is its fast gate, and `stack-up suites` the half that needs
# Docker.

include ../tooling/make/go.mk
include ../tooling/make/stack.mk

.PHONY: leakcheck-remote ci format lint test build gen check-gen stack-up suites suites-parts integration
.PHONY: test-rules rules-parts
.PHONY: policy-service e2e rehearse-messages mutation compile-cache

# A third tool directive on the terms go.mk states, and the only one no
# whole-set name reaches: `mutation` is invoked by hand and by nothing
# else, for the reasons stated at that target (#875).
GREMLINS := go tool gremlins

ci: format lint test build check-gen

format:
	$(go-format)

lint:
	$(go-vet)
	$(go-tidy-check)

test:
	$(go-test)
	@echo 'test: tests/integration and tests/e2e not covered here — they need Postgres (make -C platform stack-up suites)'

build:
	$(go-build)

# compile-cache compiles what the gate and the suites compile, tests and
# the tools among them, and runs none of it: what it leaves is Go's own
# build and module caches (.github/workflows/cache.yml).
compile-cache:
	go build ./...
	go build tool
	go vet ./...
	go test -exec true ./...
	go test -exec true -tags policyservice ./tests/integration/

# gen regenerates everything derived from a source of truth: the
# OpenAPI servers, sqlc queries, and mocks. The client of
# the browser API is lib/platform-sdk-go's, and the commands derived
# from it garam-cli's (ADR-0132).
gen:
	$(OAPI_CODEGEN) --config api/oapi-codegen.yaml $(GARAM_API)/openapi.yaml
	$(OAPI_CODEGEN) --config api/machine-codegen.yaml $(GARAM_API)/machine.yaml
	$(OAPI_CODEGEN) --config api/cluster-connection-codegen.yaml $(CLUSTER_CONNECTION_SPEC)
	$(SQLC) generate
	$(MOCKERY)
	$(MAKE) -C yjs build

# The output each generator owns, read from its config, since no
# generator answers "what do I own" and none deletes what it stops
# producing; the Yjs bundle is the one output platform/yjs/build.mjs
# names (ADR-0338). The paths are literal rather than globs: a glob expands
# against the working tree, so a deleted generated directory would fall
# outside it and read as clean (#360).
GEN_PATHS := $(shell { echo internal/document/yjs/engine.gen.js; sed -n 's|^output: ||p' api/oapi-codegen.yaml api/machine-codegen.yaml api/cluster-connection-codegen.yaml; \
	sed -n 's|^        out: ||p' sqlc.yaml; \
	sed -n 's|^  $(shell sed -n 's/^module //p' go.mod)/\(.*\):$$|\1/mocks|p' .mockery.yaml; } | sort -u)

check-gen:
	$(go-check-gen)

# pinned-module-dir answers the folder, in the module cache, of the
# module go.mod pins at the path it is given, downloading it first.
pinned-module-dir = $(shell go mod download $(1) && go list -m -f '{{.Dir}}' $(1))

# The browser API's and the machine API's specifications are garam's,
# openapi.yaml and machine.yaml in the github.com/garamsh/garam/api
# module, read at the version go.mod pins; gen reads them in the module
# cache and no copy is kept (ADR-0333). The lookup runs only when gen
# does.
GARAM_API = $(call pinned-module-dir,github.com/garamsh/garam/api)

# cluster-connection v1alpha1's specification is garam's,
# bot/api/cluster-connection/v1alpha1/openapi.yaml, read from the
# github.com/garamsh/garam/bot/api module at the version go.mod pins;
# gen reads it in the module cache and no copy is kept (ADR-0196,
# ADR-0333). The lookup runs only when gen does.
CLUSTER_CONNECTION_SPEC = $(call pinned-module-dir,github.com/garamsh/garam/bot/api)/cluster-connection/v1alpha1/openapi.yaml

# The stack the suites below run against: postgres, the openbao
# `integration` signs against, the rustfs it keeps objects in, and the backend policy-service asks the
# policy service of.
stack-up:
	@$(MAKE) --no-print-directory -C ../deploy/local db-up backend-up

suites: integration e2e policy-service

# The rule tests and their stack, as suites-parts names a suite's:
# tooling/ci/affected.sh reads this where it leaves the suites out.
rules-parts:
	@echo test-rules db-up

# The same suites in parts CI runs side by side, each with the verbs of
# deploy/local that bring up what it needs: `integration` and
# `policy-service` in shards, since on one runner each takes as long as
# go test's default limit of ten minutes or longer.
# tooling/ci/affected.sh reads these lines.
INTEGRATION_SHARDS := 1of3 2of3 3of3
POLICY_SERVICE_SHARDS := 1of3 2of3 3of3

suites-parts:
	@printf '%s db-up\n' $(INTEGRATION_SHARDS:%=integration-%)
	@printf '%s db-up backend-up\n' e2e $(POLICY_SERVICE_SHARDS:%=policy-service-%)

INTEGRATION_PKGS = $(call go-test-pkgs,./tests/integration/...)
INTEGRATION_TEST_FILES = $(call go-test-files,./tests/integration/...)
E2E_PKGS = $(call go-test-pkgs,./tests/e2e/...)
E2E_TEST_FILES = $(call go-test-files,./tests/e2e/...)
# integration runs the store round-trips and the services over them in
# process, against real Postgres, the Transit custodian against the
# dev OpenBao and the object store's port against the dev RustFS (see
# deploy/local's db-up).
#
# integration-<k>of<n> runs one shard of it (go-test-shard). It needs no
# stack.
INTEGRATION_TIMEOUT := 20m
INTEGRATION_ENV = GARAM_TEST_DATABASE_URL='$(TEST_DATABASE_URL)' GARAM_TEST_POSTGRES_CONTAINER='$(DB_CONTAINER)' \
	GARAM_TEST_OPENBAO_ADDR='https://$(OPENBAO_HOST_ADDR)' \
	GARAM_TEST_OPENBAO_CONTAINER='$(OPENBAO_CONTAINER)' \
	GARAM_TEST_S3_ENDPOINT='http://$(RUSTFS_HOST_ADDR)'

define integration-needs
	@echo 'integration: $(words $(INTEGRATION_PKGS)) packages, $(words $(INTEGRATION_TEST_FILES)) test files, against $(TEST_DB_NAME), the openbao at $(OPENBAO_HOST_ADDR) and the rustfs at $(RUSTFS_HOST_ADDR)'
	@test -n '$(INTEGRATION_PKGS)' || { echo 'integration: nothing to run — no package under ./tests/integration/... holds a test file'; exit 1; }
	@test -n '$(TEST_DATABASE_URL)' || { echo "integration: no postgres published on this host — run make -C platform stack-up" >&2; exit 1; }
	@test -n '$(OPENBAO_HOST_ADDR)' && test -n '$(OPENBAO_CONTAINER)' || { echo "integration: no openbao published on this host — run make -C platform stack-up" >&2; exit 1; }
	@test -n '$(RUSTFS_HOST_ADDR)' || { echo "integration: no rustfs published on this host — run make -C platform stack-up" >&2; exit 1; }
endef

# test-rules runs the integration tests that hold a rule over the whole
# schema or source tree, those tests/rule-tests.txt names. They take
# seconds, so a pull request runs them and no other test of the suite;
# `integration` runs them as well.
test-rules:
	$(integration-needs)
	@set -e; run=$$(sed -e 's/#.*//' -e '/^[[:space:]]*$$/d' tests/rule-tests.txt | paste -sd '|' -); \
	test -n "$$run" || { echo 'test-rules: tests/rule-tests.txt names no test' >&2; exit 1; }; \
	echo "test-rules: $$(echo "$$run" | tr '|' '\n' | wc -l) tests"; \
	$(INTEGRATION_ENV) go test -count=1 -timeout $(INTEGRATION_TIMEOUT) -run "^($$run)\$$" ./tests/integration/

# go-test-shard runs the k-th of n shards of a suite, given as <k>of<n>
# with the suite's build tags and environment. Its test names are dealt
# out longest first, each to the shard that holds the least so far, by the
# seconds tests/slow-tests.txt gives and SHORT_TEST_SECONDS for a name it
# does not, so every shard computes the same deal and the shards hold each
# test once between them. A tagged suite's tests are those the tag adds.
# `go test -list` failing, or a shard with no test, fails.
shard-k = $(firstword $(subst of, ,$(1)))
shard-n = $(lastword $(subst of, ,$(1)))
SHORT_TEST_SECONDS := 0.6
define go-test-shard
	@set -e; export $(3); all=$$(mktemp); skip=$$(mktemp); trap 'rm -f "$$all" "$$skip"' EXIT; \
	go test $(2) -list . $(INTEGRATION_PKGS) >"$$all"; $(if $(2),go test -list . $(INTEGRATION_PKGS) >"$$skip";) \
	run=$$(grep -E '^(Test|Fuzz|Example)' "$$all" | grep -vxF -f "$$skip" | awk -v short=$(SHORT_TEST_SECONDS) 'FILENAME != "-" { if ($$1 != "#") weight[$$2] = $$1; next } { print (($$1 in weight) ? weight[$$1] : short), $$1 }' tests/slow-tests.txt - \
		| LC_ALL=C sort -k1,1nr -k2,2 \
		| awk -v n=$(call shard-n,$(1)) -v k=$(call shard-k,$(1)) '{ least = 1; for (i = 2; i <= n; i++) if (load[i] < load[least]) least = i; load[least] += $$1; if (least == k) print $$2 }' \
		| paste -sd '|' -); \
	test -n "$$run" || { echo 'shard $(1): no test to run' >&2; exit 1; }; \
	echo "shard $(1): $$(echo "$$run" | tr '|' '\n' | wc -l) tests"; \
	go test $(2) -count=1 -v -timeout $(INTEGRATION_TIMEOUT) -run "^($$run)\$$" $(INTEGRATION_PKGS)
endef

integration:
	$(integration-needs)
	$(INTEGRATION_ENV) go test -count=1 -timeout $(INTEGRATION_TIMEOUT) $(INTEGRATION_PKGS)

.PHONY: $(INTEGRATION_SHARDS:%=integration-%)
$(INTEGRATION_SHARDS:%=integration-%): integration-%:
	$(integration-needs)
	$(call go-test-shard,$*,,$(INTEGRATION_ENV))

# policy-service runs the platform's suites that ask the stack's real
# policy service: what it decides, what the relay writes to it and what
# the platform asks of it. It needs the whole backend (make -C
# deploy/local backend-up), which publishes the service on loopback
# under a certificate naming localhost and leaves that certificate and
# the platform's signing key in POLICY_LOCAL_DIR
# (deploy/local/README.md §policy). The tag keeps the suite out of
# `integration`.
#
# policy-service-<k>of<n> runs one shard of it, as integration's do.
define policy-service-needs
	@test -n '$(TEST_DATABASE_URL)' || { echo "policy-service: no postgres published on this host — run make -C platform stack-up" >&2; exit 1; }
	@test -n '$(POLICY_HOST_ADDR)' || { echo "policy-service: no policy service published on this host — run make -C platform stack-up" >&2; exit 1; }
	@test -r '$(POLICY_LOCAL_DIR)/ca.pem' && test -r '$(POLICY_LOCAL_DIR)/signing.pem' || { echo "policy-service: no ca.pem and signing.pem in $(POLICY_LOCAL_DIR) — run make -C platform stack-up" >&2; exit 1; }
	@echo 'policy-service: the policy service at $(POLICY_HOST_ADDR), trusting and signing with the files in $(POLICY_LOCAL_DIR)'
endef
POLICY_SERVICE_ENV = GARAM_TEST_DATABASE_URL='$(TEST_DATABASE_URL)' POLICY_SERVICE_ADDR='$(POLICY_HOST_ADDR)' \
	POLICY_SERVICE_CA='$(POLICY_LOCAL_DIR)/ca.pem' POLICY_SERVICE_KEY='$(POLICY_LOCAL_DIR)/signing.pem' \
	POLICY_SERVICE_ISSUER=http://garam.localhost:3001/api

policy-service:
	$(policy-service-needs)
	$(call go-test-shard,1of1,-tags policyservice,$(POLICY_SERVICE_ENV))

.PHONY: $(POLICY_SERVICE_SHARDS:%=policy-service-%)
$(POLICY_SERVICE_SHARDS:%=policy-service-%): policy-service-%:
	$(policy-service-needs)
	$(call go-test-shard,$*,-tags policyservice,$(POLICY_SERVICE_ENV))

# e2e runs the built binary as the processes a deployment runs, against
# the same Postgres.
e2e:
	@echo 'e2e: $(words $(E2E_PKGS)) packages, $(words $(E2E_TEST_FILES)) test files, against $(TEST_DB_NAME)'
	@test -n '$(E2E_PKGS)' || { echo 'e2e: nothing to run — no package under ./tests/e2e/... holds a test file'; exit 1; }
	@test -n '$(TEST_DATABASE_URL)' || { echo "e2e: no postgres published on this host — run make -C platform stack-up" >&2; exit 1; }
	@test -n '$(POLICY_HOST_ADDR)' || { echo "e2e: no policy service published on this host — run make -C platform stack-up" >&2; exit 1; }
	@test -r '$(POLICY_LOCAL_DIR)/ca.pem' && test -r '$(POLICY_LOCAL_DIR)/signing.pem' || { echo "e2e: no ca.pem and signing.pem in $(POLICY_LOCAL_DIR) — run make -C platform stack-up" >&2; exit 1; }
	GARAM_TEST_DATABASE_URL='$(TEST_DATABASE_URL)' GARAM_TEST_POLICY_ADDR='$(POLICY_HOST_ADDR)' \
		GARAM_TEST_POLICY_CA='$(POLICY_LOCAL_DIR)/ca.pem' GARAM_TEST_POLICY_KEY='$(POLICY_LOCAL_DIR)/signing.pem' \
		go test -count=1 $(E2E_PKGS)

# rehearse-messages takes a made-up database of the release BEFORE names,
# a commit, whose migrations this one adds to, through the migrations and
# the sealing of its messages and back, killing each half way, and
# compares what each release reads (deployment-needs.md §Cowork root
# key). It needs what e2e does and the shell of its Postgres, whose files
# and log it searches. It is run by hand before a deployment, so the tag
# keeps it out of `e2e`.
rehearse-messages:
	@test -n '$(BEFORE)' || { echo "rehearse-messages: name the release before, as in make -C platform rehearse-messages BEFORE=v0.1.4" >&2; exit 1; }
	@test -n '$(TEST_DATABASE_URL)' && test -n '$(DB_CONTAINER)' || { echo "rehearse-messages: no postgres published on this host — run make -C platform stack-up" >&2; exit 1; }
	@test -n '$(POLICY_HOST_ADDR)' || { echo "rehearse-messages: no policy service published on this host — run make -C platform stack-up" >&2; exit 1; }
	@test -r '$(POLICY_LOCAL_DIR)/ca.pem' && test -r '$(POLICY_LOCAL_DIR)/signing.pem' || { echo "rehearse-messages: no ca.pem and signing.pem in $(POLICY_LOCAL_DIR) — run make -C platform stack-up" >&2; exit 1; }
	GARAM_TEST_DATABASE_URL='$(TEST_DATABASE_URL)' GARAM_TEST_POLICY_ADDR='$(POLICY_HOST_ADDR)' \
		GARAM_TEST_POLICY_CA='$(POLICY_LOCAL_DIR)/ca.pem' GARAM_TEST_POLICY_KEY='$(POLICY_LOCAL_DIR)/signing.pem' \
		GARAM_TEST_DB_CONTAINER='$(DB_CONTAINER)' GARAM_REHEARSE_BEFORE='$(BEFORE)' \
		go test -count=1 -v -tags rehearse -run '^TestRehearseMessages$$' ./tests/e2e/

# leakcheck-remote carries words, a file's name and a login value from a
# phone to a PC through `serve api` and searches the database, the log
# and the process's memory for them. It needs
# Linux and a Postgres of its own, and is run by hand before the remote
# connection is opened to anyone, so the tag keeps it out of `e2e`.
leakcheck-remote:
	@test -n '$(TEST_DATABASE_URL)' || { echo "leakcheck-remote: no postgres published on this host — run make -C platform stack-up" >&2; exit 1; }
	GARAM_TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -count=1 -v -tags leakcheck -run '^TestRemoteWords_' ./tests/e2e/

# mutation runs gremlins over internal/ and reports the mutants no test
# noticed; docs/architecture/README.md §Operation records why it is in
# no workflow and what the coefficient and TMPDIR cost (#875). The
# default coefficient times every mutant out and gremlins still exits 0,
# so the counts are read from its report, removed first since it writes
# none when it finds nothing, and zero tested fails. Point TMPDIR at a
# disk: each worker copies the module.
MUTATION_COEFFICIENT := 300
MUTATION_REPORT := mutation.json

mutation:
	@echo 'mutation: internal/, coefficient $(MUTATION_COEFFICIENT), report $(MUTATION_REPORT)'
	@rm -f '$(MUTATION_REPORT)'
	@$(GREMLINS) unleash --timeout-coefficient $(MUTATION_COEFFICIENT) -o '$(CURDIR)/$(MUTATION_REPORT)' internal
	@killed="$$(sed -n 's/.*"mutants_killed":\([0-9]*\).*/\1/p' '$(MUTATION_REPORT)')"; \
		lived="$$(sed -n 's/.*"mutants_lived":\([0-9]*\).*/\1/p' '$(MUTATION_REPORT)')"; \
		efficacy="$$(sed -n 's/.*"test_efficacy":\([0-9.]*\).*/\1/p' '$(MUTATION_REPORT)')"; \
		test -n "$$killed" && test -n "$$lived" && test -n "$$efficacy" \
			|| { echo 'mutation: $(MUTATION_REPORT) carried no counts — the parse above stopped matching'; exit 1; }; \
		echo "mutation: $$killed killed, $$lived survived, efficacy $$efficacy%"; \
		test "$$((killed + lived))" -gt 0 \
			|| { echo 'mutation: no mutant was tested — every one timed out or none was found, and neither is a result'; exit 1; }
