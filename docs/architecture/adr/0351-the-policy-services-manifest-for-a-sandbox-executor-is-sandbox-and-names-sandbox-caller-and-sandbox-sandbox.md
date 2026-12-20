# ADR 0351: The policy service's manifest for a sandbox executor is `sandbox` and names `Sandbox::Caller` and `Sandbox::Sandbox`

> Status: accepted
> Date: 2026-12-20

The follow-up of garam ADR-0352, drafted for garam#3174 bundle 2. It
amends ADR-0348 in the name of the manifest and of its registered
service; its other decisions stand.

## Context

- **ADR-0348 named the outside service's manifest `mvmd`**, with the
  entity types `Mvmd::Caller` and `Mvmd::Sandbox` and the actions
  `mvmd:sandbox.*`, as mvmd's ADR 0125 words them.
- **The workspace node API is now a neutral specification**
  (`garamsh/sandbox-capabilities`), and mvmd is one implementation of
  it. garam ADR-0352 renames the GRN catalogue's service to `sandbox`,
  and `check-gen` fails until the manifests generate the same catalogue.

## Decision

**Decision (sauce, 2026-12-20, cupa's cleanup): the manifest, the Cedar
namespace and the registered service are named for what they decide, a
sandbox, and not for the executor.**

1. **`policy/schema/mvmd.cedarschema` becomes
   `policy/schema/sandbox.cedarschema`**, `@service("sandbox")`, in the
   namespace `Sandbox`: `Sandbox::Caller` and `Sandbox::Sandbox`, and
   the actions `sandbox:sandbox.<verb>`. The actions' principals,
   resources and contexts do not change.
2. **A registration of an outside service names `"service": "sandbox"`**;
   `mvmd` names no manifest service, so a registration that names it
   stops the service at start.
3. **A question's short names are unchanged** (`caller`, `sandbox`,
   `sandbox.wake`), so a node agent's request reads as before; only
   the qualified names an organization's `permit` writes change.
4. **The `sub` a node agent's token carries is the registration's**, and
   is not renamed.
5. **No old name is kept**, as nothing is released.

## Consequences

- `platform/go.mod` pins the `lib/grn` version that carries the `sandbox`
  catalogue, so `check-gen` agrees with the manifests.
- An organization's `permit` naming `Mvmd::Caller` names nothing; none
  exists before the first release.

## Signs the decision was wrong

- A second executor's node agent needs an action that a `sandbox`
  service cannot hold beside the first's.

## Options considered

- **Keep `mvmd.cedarschema` and add `sandbox.cedarschema`.** Rejected:
  two manifests for the same actions, and a catalogue with both names.
