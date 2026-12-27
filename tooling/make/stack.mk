# Where the local stack deploy/local/Makefile brings up is published on
# this host, shared by every module whose suites run against it (#1661),
# so each address and database name is written once.

STACK_ROOT := $(abspath $(dir $(lastword $(MAKEFILE_LIST)))/../..)

# Each linked worktree's stack is a compose project of its own, named by
# git's name for the worktree, on ports Docker picks, so its containers,
# volumes and databases are its own and `make stack-delete` removes them
# and no other's. The main checkout keeps the compose file's own project,
# `garam-local`, and its ports. Both Go suites migrate TEST_DB_NAME and
# the integration suite truncates every table.
WORKTREE := $(shell git rev-parse --git-dir | sed -n 's|.*/worktrees/||p' | tr 'A-Z' 'a-z' | tr -c 'a-z0-9_\n-' '_')
ifneq ($(WORKTREE),)
export COMPOSE_PROJECT_NAME := garam-local_$(WORKTREE)
GARAM_DB_PORT ?= 0
GARAM_OPENBAO_PORT ?= 0
GARAM_RUSTFS_PORT ?= 0
GARAM_POLICY_PORT ?= 0
GARAM_LOCAL_API_PORT ?= 0
GARAM_LOCAL_METRICS_PORT ?= 0
export GARAM_DB_PORT GARAM_OPENBAO_PORT GARAM_RUSTFS_PORT GARAM_POLICY_PORT GARAM_LOCAL_API_PORT GARAM_LOCAL_METRICS_PORT
endif

TEST_DB_NAME ?= garam_test
export TEST_DB_NAME

# STACK_PREBUILT=1 has the stack and the browser suites run the images
# `make image-load` put in the local store, garam/<name>:ci, and build
# none: a CI run builds each image once and every suite reads that one
# (.github/workflows/ci.yml). Empty, the default, builds from the tree.
STACK_PREBUILT ?=
ifneq ($(filter-out 1,$(STACK_PREBUILT)),)
$(error STACK_PREBUILT is '$(STACK_PREBUILT)', and 1 is the one value it takes)
endif

COMPOSE_LOCAL := docker compose -f $(STACK_ROOT)/deploy/local/docker-compose.yml$(if $(STACK_PREBUILT), -f $(STACK_ROOT)/deploy/local/docker-compose.prebuilt.yml)
export COMPOSE_LOCAL

# Where the api and the dev Postgres are published on this host, asked
# of compose at the moment each is used. GARAM_LOCAL_API_PORT and
# GARAM_DB_PORT move them, from deploy/local/.env as readily as from the
# environment, and a second copy of either here would be the copy that
# goes stale. Each is empty when nothing is published, which the suites
# report rather than dial.
API_HOST_ADDR = $(shell $(COMPOSE_LOCAL) port api 8080 2>/dev/null | sed 's/^127\.0\.0\.1/localhost/')
DB_HOST_ADDR = $(shell $(COMPOSE_LOCAL) port postgres 5432 2>/dev/null | sed 's/^127\.0\.0\.1/localhost/')
# The api that signs people up by email and the mailbox its mail lands
# in, which mailing-up publishes on a free port each.
MAILING_API_HOST_ADDR = $(shell $(COMPOSE_LOCAL) port api-mailing 8080 2>/dev/null | sed 's/^127\.0\.0\.1/localhost/')
MAILBOX_HOST_ADDR = $(shell $(COMPOSE_LOCAL) port mailbox 8025 2>/dev/null | sed 's/^127\.0\.0\.1/localhost/')
# The dev OpenBao `integration` signs against (ADR-0104), rewritten to
# localhost because its TLS certificate names that; GARAM_OPENBAO_PORT
# moves it. The container is named so the suite can read the CA and
# root token the dev server generated.
OPENBAO_HOST_ADDR = $(shell $(COMPOSE_LOCAL) port openbao 8200 2>/dev/null | sed 's/^127\.0\.0\.1/localhost/')
OPENBAO_CONTAINER = $(shell $(COMPOSE_LOCAL) ps -q openbao 2>/dev/null)
# The dev Postgres's container, which holds the pg_dump and the psql of
# the server's own version.
DB_CONTAINER = $(shell $(COMPOSE_LOCAL) ps -q postgres 2>/dev/null)
# The dev RustFS `integration` keeps objects in (ADR-0385), and the
# bucket rustfs-bucket makes in it; GARAM_RUSTFS_PORT moves it.
RUSTFS_HOST_ADDR = $(shell $(COMPOSE_LOCAL) port rustfs 9000 2>/dev/null | sed 's/^127\.0\.0\.1/localhost/')
# The policy service backend-up publishes on loopback, as compose
# reports it (127.0.0.1, which its certificate names beside `policy`
# and localhost); GARAM_POLICY_PORT moves it. POLICY_LOCAL_DIR is where the stack's
# policy-host one-shot leaves the certificate (ca.pem) a suite on the
# host trusts and the key (signing.pem) the platform signs its calls
# with, owned by POLICY_LOCAL_UID, the account running make. The
# directory is made at mode 700 by backend-up and is the stack's own
# throwaway material; nothing prints or commits it.
POLICY_HOST_ADDR = $(shell $(COMPOSE_LOCAL) port policy 8443 2>/dev/null)
POLICY_LOCAL_DIR ?= $(STACK_ROOT)/deploy/local/policy-local
POLICY_LOCAL_UID := $(shell id -u)
export POLICY_LOCAL_DIR POLICY_LOCAL_UID

# Empty rather than half a URL when no Postgres is published, so the
# suites have one thing to test. Set it in the environment to run them
# against a database outside compose.
TEST_DATABASE_URL ?= $(if $(DB_HOST_ADDR),postgres://garam:garam@$(DB_HOST_ADDR)/$(TEST_DB_NAME)?sslmode=disable)

# The Playwright suites seed sessions for the api they drive, so this
# URL names the stack's own `garam` rather than a database of its own.
# Empty and overridable on the same terms as the line above.
WEB_E2E_DATABASE_URL ?= $(if $(DB_HOST_ADDR),postgres://garam:garam@$(DB_HOST_ADDR)/garam?sslmode=disable)

# Where a shard of a suite leaves the names of the tests it ran, and
# where `shards-check` reads them. SHARDS_RAN_ROOT holds a folder for
# each module, so one place carries every module's records.
SHARDS_RAN_ROOT ?=
SHARDS_RAN_DIR ?= $(if $(SHARDS_RAN_ROOT),$(SHARDS_RAN_ROOT)/$(notdir $(CURDIR)),$(CURDIR)/.shards-ran)
