# platform/yjs — the package that bundles the platform's Yjs engine into
# the one script its Go adapter embeds (ADR-0337). It holds only the
# bundler and Yjs, so it has no gate of its own: what it builds is
# checked by `make -C platform check-gen`, which runs `build` here.

.PHONY: install build

PNPM := pnpm --dir .

install:
	$(PNPM) install --frozen-lockfile

build: install
	$(PNPM) build
