# ADR 0348: the policy service decides for registered outside services by the names mvmd gives, and an outside service asks only of its own organization's resources

> Status: accepted
> Date: 2026-12-19

Drafted for garamsh/garam#2948. The names are mvmd's (garamsh/mvmd#1149,
mvmd ADR 0125). The keys the service verifies with are ADR-0141's, now
read from the issuer's `jwks_uri` (garam#2956).

## Context

- mvmd's node agent is a policy enforcement point. Before it wakes,
  pauses, restarts, runs a command in, reads a file of, opens a
  terminal to or exposes a port of one Sandbox, it asks an AuthZEN
  decision point, finding it at `/.well-known/authzen-configuration`.
  A failure or a timeout is its denial, and the evaluations it sends
  are single ones.
- The policy service already serves AuthZEN 1.0's `evaluation`,
  `evaluations` and metadata (ADR-0149), but its callers are the
  closed list of ADR-0140: `platform` and each app's installation.
  Any other `sub` is refused however well its token verifies.
- mvmd's request names `type: "caller"` and `type: "sandbox"`, an
  action `sandbox.wake`, the sandbox's `namespace/name`, and describes
  both in `properties`; a file action's path and a port action's port
  are the action's `properties`. mvmd will not carry garam headers or
  fields.
- garam is the OIDC issuer of its services (garam#3000), so a service
  outside presents a client-credentials token that the issuer signed.

## Decision

1. **mvmd is a manifest.** `policy/schema/mvmd.cedarschema` declares
   the `mvmd` service: entity types `Mvmd::Caller` and `Mvmd::Sandbox`,
   no `@grn` and `@caller("none")`, so no caller writes either, and
   the actions of mvmd ADR 0125, `sandbox.wake`, `.pause`, `.restart`,
   `.exec`, `.terminal`, `.file.read`, `.file.write`, `.port.expose`,
   `.port.list` and `.port.close`. Their context is that ADR's:
   `time`, `request_id`, `remote_address` and `node`, with `path` of a
   file action and `port` of a port action. `.port.list` is a
   member's, as the role groups hold it; every other action is an
   owner's and an administrator's. An action's verb may now hold a dot
   (`file.read`), which ADR-0145 did not allow, since mvmd's names are
   not ours to change.
2. **An outside service is registered, not named by the code.**
   `POLICY_OUTSIDE_SERVICES_FILE` lists `{sub, service, org,
   namespaces}`. The token is verified exactly as every caller's is,
   by issuer, audience `policy`, signature, dates and lifetime; the
   `sub` then names a registration or, failing that and the closed
   list, nothing, and the call is refused. The file is read once, at
   start. A `sub` that is the closed list's, a `service` that is a
   caller's or `iam`, an organization `root`, a namespace named by two
   organizations and a field unknown all stop the service.
3. **The call is bound to its registration, not to its body.** What
   the caller wrote in its token and its URL is all garam asks of it.
   The question is read as mvmd words it: `caller` and `sandbox` are
   the service's own entity types, `sandbox.wake` is `mvmd:sandbox.wake`
   and the action's `properties` are context. The subject's and the
   resource's `properties` are accepted and ignored: no decision reads
   what the caller says of itself.
4. **A caller and a sandbox are GRNs of the registration's
   organization.** The caller `<name>` is
   `grn:<org>/mvmd/caller/<name>` and a sandbox `<namespace>/<name>` is
   `grn:<org>/mvmd/sandbox/<namespace>.<name>`, each segment escaped
   to lowercase letters, digits and `-`, any other byte as `_` and its
   two hex digits, so that two names never share one. The organization
   is the registration's, and its Org and OrgMembers are what the
   decision's slice holds: the caller is in the members, the sandbox in
   the Org, and tenant isolation, the role templates and the
   organization's own `permit`s decide as they do for a user. No store
   of entities is read, so a Sandbox need not be fed.
5. **An outside service asks only of its own organization.** It may ask
   actions of its registered service and resources `<namespace>/<name>`
   of its registered namespaces. Anything else, a namespace it was not
   given, an id with no or two slashes or an action of another
   service, is `PERMISSION_DENIED`, 403 over HTTP, before a store is
   read, and a batch is refused whole. It writes no entity: its
   `entity-changes` call and every policy write are refused. A role
   link may name a `Mvmd::Caller`, as it names a user.

## Consequences

- A cluster of an organization asks the service with the token its
  client credentials yield and no field of garam's.
- The organization's owners decide which caller may do what, by the
  role link or the `permit` they already write, naming
  `grn:<org>/mvmd/caller/<name>`.
- The GRN catalogue of `lib/grn` gains the `mvmd` actions and an empty
  `mvmd` service, so `make -C policy check-gen` fails until garam's
  `lib/grn` carries the regenerated catalogue and `platform/go.mod`
  pins it (ADR-0333).
- The issuer must issue a client-credentials token with audience
  `policy` whose `sub` is the registration's. That grant is the
  issuer's (garam#3000) and is not made here.

## Signs the decision was wrong

- An outside service must ask about a resource of an organization it
  does not belong to.
- A resource whose id is not `<namespace>/<name>` is asked.
- Registrations change often enough that a restart is the cost.

## Rejected

- **Feeding the Sandbox as an entity.** mvmd's namespaces are not
  garam's organizations, and a Sandbox is created and removed by mvmd
  faster than a feed would follow.
- **Trusting the question's own organization claim.** The caller would
  then choose its scope; the registration is the one place that says.
- **A registration in the database.** Nothing writes it yet, and a
  file is checked at start.
