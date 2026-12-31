# deploy/local — the stack the suites run against, in compose, and the
# whole stack on a local Kubernetes cluster. It has no gate of its own:
# a module whose suites need the stack names the verb here its
# `stack-up` runs (#1661), and its suites are what check this folder.

include ../../tooling/make/stack.mk

.PHONY: db-up db-down stack-delete backend-up mailing-up
.PHONY: minikube-up minikube-down minikube-start minikube-images minikube-db
.PHONY: minikube-secret minikube-migrate minikube-apps minikube-rebuild minikube-forward minikube-context

# db-up starts postgres, the openbao `integration` signs against and the
# rustfs it keeps objects in, makes rustfs's bucket, and
# creates the platform's test database beside
# `garam` where absent: Postgres has no
# CREATE DATABASE IF NOT EXISTS, so it asks psql first. Output and exit
# status are read apart, because one non-zero status cannot tell a
# failed query from a clean negative (#344).
db-up:
	$(COMPOSE_LOCAL) up -d --wait postgres openbao rustfs
	$(COMPOSE_LOCAL) run --rm -T rustfs-bucket
	@for db in $(TEST_DB_NAME); do \
		present="$$($(COMPOSE_LOCAL) exec -T postgres psql -U garam -d postgres -tAc \
			"SELECT 1 FROM pg_database WHERE datname='$$db'")" \
			|| { echo "db-up: could not ask postgres whether $$db exists" >&2; exit 1; }; \
		test -n "$$present" || $(COMPOSE_LOCAL) exec -T postgres createdb -U garam $$db || exit 1; \
	done

db-down:
	$(COMPOSE_LOCAL) rm -sf postgres openbao rustfs rustfs-bucket

# stack-delete removes this worktree's compose project, its volumes (so
# every database it made) and the images built for it. Run it before removing the worktree. It is
# refused in the main checkout, whose project holds the data you created.
stack-delete:
	@test -n '$(WORKTREE)' || { echo 'stack-delete: not a linked worktree — the main checkout'"'"'s stack is removed by hand (docker compose down -v)' >&2; exit 1; }
	$(COMPOSE_LOCAL) --profile '*' down -v --rmi local --remove-orphans

# FAILED_LOGS prints the last lines of each container that failed or is
# unhealthy, since compose names it and not why.
FAILED_LOGS = for service in $$($(COMPOSE_LOCAL) ps -a --format '{{.Service}} {{.ExitCode}} {{.Health}}' \
	| awk '$$2 != 0 || $$3 == "unhealthy" { print $$1 }'); do \
	$(COMPOSE_LOCAL) logs --no-color --tail 40 $$service; done

# backend-up starts what the browser suites drive — postgres, the
# one-shot migration, the policy service with its feed, and
# api — and returns once api answers; the profile-gated `web` service
# stays down. It builds first, migrations included, because compose
# starts an existing image stale and reports it healthy (#297). The feed
# is a one-shot, and `up --wait` fails on a container that exits, so it
# is started apart and its exit status read. policy-host is one too: it
# copies the policy service's certificate and the api's signing key into
# POLICY_LOCAL_DIR for a suite on the host (see stack.mk), made here at
# mode 700 so the copies are owned by the caller and not by Docker.
backend-up:
	$(COMPOSE_LOCAL) up -d --build --wait api policy \
		|| { $(FAILED_LOGS); exit 1; }
	@mkdir -p -m 700 '$(POLICY_LOCAL_DIR)'
	$(COMPOSE_LOCAL) up -d policy-host
	@$(COMPOSE_LOCAL) wait policy-host >/dev/null 2>&1; \
		test "$$($(COMPOSE_LOCAL) ps -a --status exited --format '{{.ExitCode}}' policy-host)" = 0 \
			|| { echo "backend-up: policy-host did not exit 0" >&2; exit 1; }
	$(COMPOSE_LOCAL) up -d --build policy-feed
	@$(COMPOSE_LOCAL) wait policy-feed >/dev/null 2>&1; \
		test "$$($(COMPOSE_LOCAL) ps -a --status exited --format '{{.ExitCode}}' policy-feed)" = 0 \
			|| { echo "backend-up: policy-feed did not exit 0" >&2; exit 1; }

# mailing-up adds what the email suite drives to what backend-up
# started: one more api, which signs people up by email, and the mailbox
# its mail lands in.
mailing-up:
	$(COMPOSE_LOCAL) up -d --build --wait api-mailing \
		|| { $(FAILED_LOGS); exit 1; }

# ---------------------------------------------------------------------
# deploy/local/minikube — the whole stack on a local Kubernetes cluster.
# Development only: every image is built into that cluster's own daemon
# and nothing is pushed or pulled, because no node here holds a registry
# credential (ADR-0020). What reconciles a real cluster is not this.
# ---------------------------------------------------------------------

# The local cluster keeps its credentials beside its own state instead
# of in ~/.kube/config, so bringing it up never writes into a kubeconfig
# holding credentials for a real cluster. An exported KUBECONFIG wins,
# so `KUBECONFIG=~/.kube/config make -C deploy/local minikube-up` merges
# the context into your own.
KUBECONFIG ?= $(HOME)/.minikube/kubeconfig
export KUBECONFIG

# Every command names the context, so nothing in this file can reach a
# cluster that is not the local one, whichever kubeconfig it reads.
# minikube names the context after its profile, so one variable moves
# the cluster, its daemon and the context together; the key-material
# scripts take it as an argument.
MINIKUBE_PROFILE ?= minikube
KUBECTL_MINIKUBE := kubectl --context $(MINIKUBE_PROFILE)
MINIKUBE := minikube --profile $(MINIKUBE_PROFILE)
KUBECTL_LOCAL := $(KUBECTL_MINIKUBE) --namespace garam-local
MINIKUBE_DIR := minikube

# The CloudNativePG operator, pinned to the commit carrying the
# manifest; deploy/local/minikube/README.md §What runs records why
# v1.30.0 and where its advisories are re-checked. Nothing proposes a
# bump, so it is the PM's to move (AGENTS.md §Roles).
CNPG_MANIFEST := https://raw.githubusercontent.com/cloudnative-pg/cloudnative-pg/4b5e244a7d031f67e025c83c1555e7726ecbbfa1/releases/cnpg-1.30.0.yaml

minikube-up: minikube-start minikube-db minikube-secret minikube-rebuild

# minikube-rebuild is everything a code change touches: the key
# material the processes mount (kept when present), the images, the
# migrations the new code expects, and the processes that run it. The
# bring-up above composes it rather than restating its steps, so the two
# cannot come apart.
minikube-rebuild: minikube-secret minikube-images minikube-migrate minikube-apps

# Every kubectl recipe needs the apiserver reachable through the project
# kubeconfig, and `minikube status` does not answer that: a cluster
# started outside make writes the new apiserver port into ~/.kube/config
# and leaves this file stale behind a Running process, which status's
# exit code also reports as failure. Ask the file itself and repair it
# with update-context; boot only when the apiserver process is down.
minikube-context:
	@$(KUBECTL_MINIKUBE) get --raw=/healthz >/dev/null 2>&1 || { \
		test "$$($(MINIKUBE) status --format '{{.APIServer}}' 2>/dev/null | head -n 1)" = Running \
			|| $(MINIKUBE) start --driver=docker; \
		$(MINIKUBE) update-context; \
	}

# minikube-start brings up the cluster and the Postgres operator, and is
# a no-op on both when they are already there. The CRDs are past the
# annotation size a client-side apply writes, so the apply is
# server-side.
minikube-start: minikube-context
	$(KUBECTL_MINIKUBE) apply --server-side -f $(CNPG_MANIFEST)
	$(KUBECTL_MINIKUBE) -n cnpg-system rollout status deployment/cnpg-controller-manager --timeout=300s

# minikube-images builds the four images (ADR-0020) into the cluster's
# own daemon, which docker-env points the client at for the length of
# the recipe. Nothing is pushed, and the manifests pull Never, so what
# runs is what was built here. The Dockerfiles sit outside the context
# they build — `minikube image build` uploads the context and cannot
# reach them — and these are the same contexts the compose file uses.
minikube-images:
	eval "$$($(MINIKUBE) docker-env --shell bash)"; \
		docker build -t garam:local -f Dockerfile ../.. && \
		docker build -t garam-web:local -f Dockerfile.web --build-arg APP=platform-web ../.. && \
		docker build -t garam-site:local -f Dockerfile.web --build-arg APP=site-web ../.. && \
		docker build -t policy:local -f Dockerfile.policy ../..

# minikube-db creates the namespace everything else lands in and the
# Postgres cluster CNPG reconciles, and returns once it is reachable.
# The operator reports the cluster ready before its Service carries a
# routable endpoint, and everything downstream connects through that
# Service — so the second wait is on the endpoint the migration
# actually dials, not on the condition next to it.
minikube-db: minikube-context
	$(KUBECTL_MINIKUBE) apply -f $(MINIKUBE_DIR)/namespace.yaml
	$(KUBECTL_MINIKUBE) apply -f $(MINIKUBE_DIR)/postgres.yaml
	$(KUBECTL_LOCAL) wait --for=condition=Ready cluster/postgres --timeout=300s
	$(KUBECTL_LOCAL) wait --for=jsonpath='{.endpoints[0].conditions.ready}'=true endpointslice -l kubernetes.io/service-name=postgres-rw --timeout=120s

minikube-secret: minikube-context
	$(MINIKUBE_DIR)/machine-key-material.sh $(MINIKUBE_PROFILE)
	$(MINIKUBE_DIR)/policy-key-material.sh $(MINIKUBE_PROFILE)

# minikube-migrate applies pending migrations and waits for them. A
# Job's pod template is immutable, so the finished one is deleted rather
# than updated. postgres.yaml is applied again first: it holds the
# databases the migrations run against, so a cluster brought up before
# one was added gets it here.
minikube-migrate: minikube-context
	$(KUBECTL_MINIKUBE) apply -f $(MINIKUBE_DIR)/postgres.yaml
	$(KUBECTL_LOCAL) delete job migrate --ignore-not-found
	$(KUBECTL_LOCAL) apply -f $(MINIKUBE_DIR)/migrate-job.yaml
	$(KUBECTL_LOCAL) wait --for=condition=complete job/migrate --timeout=300s

# minikube-apps starts the policy service, the three serve processes,
# the console and the site, and reports what is running rather than
# that it finished. Each pod template is stamped with the id of the
# image it runs, so a rebuilt image is a changed Deployment the apply
# rolls and an unrebuilt one restarts nothing — which a mutable tag
# alone cannot tell apart.
minikube-apps: minikube-context
	@eval "$$($(MINIKUBE) docker-env --shell bash)"; \
		id="$$(docker image inspect --format '{{.Id}}' garam:local)" && \
		web_id="$$(docker image inspect --format '{{.Id}}' garam-web:local)" && \
		site_id="$$(docker image inspect --format '{{.Id}}' garam-site:local)" && \
		policy_id="$$(docker image inspect --format '{{.Id}}' policy:local)" && \
		echo "minikube-apps: garam:local=$$id garam-web:local=$$web_id garam-site:local=$$site_id policy:local=$$policy_id" && \
		sed -e "s|GARAM_IMAGE_ID|$$id|" -e "s|GARAM_WEB_IMAGE_ID|$$web_id|" -e "s|GARAM_SITE_IMAGE_ID|$$site_id|" -e "s|GARAM_POLICY_IMAGE_ID|$$policy_id|" $(MINIKUBE_DIR)/garam.yaml \
		| $(KUBECTL_LOCAL) apply -f -
	@for d in policy api machine web site; do $(KUBECTL_LOCAL) rollout status deployment/$$d --timeout=300s; done
	@$(KUBECTL_LOCAL) get pods

# minikube-forward is how the console and the site are reached: the
# Services are cluster-internal and there is no ingress, so nothing
# leaves the machine without this. The session cookie is host-only
# (ADR-0131), so a browser reaches them as console.garam.localhost:3000
# and garam.localhost:3001, the hosts compose serves them on. It holds
# the terminal until interrupted.
minikube-forward: minikube-context
	@trap 'kill $$(jobs -p)' EXIT; \
		$(KUBECTL_LOCAL) port-forward service/web 3000:3000 & \
		$(KUBECTL_LOCAL) port-forward service/site 3001:3000 & \
		wait

# minikube-down removes the stack, its database volume and its key
# material, and leaves the cluster and the operator up.
minikube-down:
	$(KUBECTL_MINIKUBE) delete -f $(MINIKUBE_DIR)/namespace.yaml --ignore-not-found
