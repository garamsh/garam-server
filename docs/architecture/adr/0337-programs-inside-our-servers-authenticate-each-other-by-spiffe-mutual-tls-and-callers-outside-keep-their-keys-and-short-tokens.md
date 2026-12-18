# ADR 0337: Programs inside our servers authenticate each other by SPIFFE mutual TLS, and callers outside keep their keys and short tokens

> Status: accepted
> Date: 2026-12-18

The owner's decision of 2026-12-15 (programs authenticate each other by
SPIFFE ID and mutual TLS), recorded on garamsh/garam#2955, which asks
this record to settle the points below. It is garam-server's next
number after ADR-0336; garam's own records number apart (ADR-0333), so
garam's ADR-0337 is another record. Facts about this repository hold at
`e313be78`, and about mvmd at its ADR 0125 on `dev`
(garamsh/mvmd#1071).

## Context

- **The record says the opposite of the direction.**
  [ADR-0100](./0100-every-machine-caller-authenticates-with-a-garam-issued-credential-and-short-lived-tokens-over-server-tls.md)
  retired client certificates for every machine caller: each presents a
  token over TLS that authenticates the server alone.
  [ADR-0102](./0102-an-operator-proves-its-identity-by-private-key-jwt-and-agents-share-enrollment.md)
  kept that transport when it moved the operator to `private_key_jwt`.
- **What one of our programs presents to another today** is a bearer
  credential of garam's own making:
  - `serve api` and `serve machine` reach the policy service over TLS
    checked against `GARAM_POLICY_CA_FILE`, presenting a token they
    sign themselves whose `sub` is `platform`
    ([ADR-0138](./0138-a-caller-of-the-policy-service-presents-a-short-lived-signed-token-and-owners-write-entities-through-a-sequenced-rpc.md),
    [ADR-0140](./0140-owners-feed-the-policy-service-from-a-dirty-set-of-entities-read-at-delivery-and-a-caller-is-a-closed-list-of-services.md));
    the policy service tells its callers apart by that `sub` alone;
  - codehub reaches the machine listener's `/oauth/token` and
    `/oauth/introspect` with an assertion signed by a deployment key
    garam reads from `GARAM_IDENTITY_SERVICE_KEYS_FILE` or a JWKS URL
    ([ADR-0192](./0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md)
    decision 5), and the policy service with the issuer's token for
    its installation in an organization;
  - the policy service reads its own pair once at start
    (`policy/crates/server/src/tls.rs:159`).
- **Callers outside our servers are a different case.** A connector in
  an organization's cluster registers a key it generated and exchanges
  assertions for hourly tokens
  ([ADR-0184](./0184-a-connected-cluster-is-a-machine-identity-that-registers-once-with-a-one-time-token-and-a-key-it-generates.md),
  ADR-0192); a bot and a PC present tokens. An organization runs its
  cluster and need not trust garam's tokens (garamsh/garam#2998), and
  cannot be asked to run our identity system.
- **mvmd took the same standards for its node API** (mvmd ADR 0125): a
  caller authenticated by mutual TLS is one whose certificate carries
  exactly one URI SAN `spiffe://<trust domain>/…` chaining to that
  domain's bundle; its `source` is `spiffe` and its `issuer` the trust
  domain; the settings are `trustDomain` and `bundleFile` or
  `workloadAPISocket`; certificates come from the operator's CA by
  cert-manager or SPIRE, and mvmd runs no enrollment. Our servers call
  no node API (garamsh/garam#2998).
- **No privileged container runs on our hosts** (the project's working
  rules), which weighs on what issues certificates.

## Decision

1. **Scope.** The programs inside our servers are `garam serve api`,
   `garam serve machine`, `policy serve` and codehub as we run it
   beside them. Every connection from one of them to another is mutual
   TLS 1.3 with X.509-SVIDs (the SPIFFE X.509-SVID standard): each side
   presents its SVID, and the receiving side refuses a peer that
   presents none, one that does not chain to the trust bundle, or one
   whose SPIFFE ID is not on its list of peers. Callers outside our
   servers are item 6's.
2. **The SPIFFE ID** is
   `spiffe://<trust domain>/ns/<namespace>/sa/<service account>`, the
   one URI SAN of the SVID. Each program runs under a service
   account of its own, so the ID names the program. The trust domain is
   one per deployment and set by configuration, `garam.sh` for our
   production, so one deployment's SVIDs are refused by another's. It
   is never an organization's, and no organization's program is given
   an ID in it.
3. **cert-manager issues and renews the SVIDs.** One `Certificate` per
   program, with the SPIFFE ID as its one URI SAN and the client and
   server authentication usages, issued by a CA `Issuer` dedicated to
   the trust domain in the one namespace our servers run in. That
   authority signs SVIDs and nothing else: not the machine listener's
   pair, whose own authority
   [ADR-0040](./0040-a-pinned-garam-server-certificate-that-rotates-without-a-restart.md)
   decides, and nothing of an organization's.
   - An SVID lives 24 hours and cert-manager renews it 8 hours before
     its end. The pair reaches the program as files from the
     certificate's Secret, the key owner-only.
   - trust-manager publishes the authority's certificate as the trust
     bundle, a file in each program.
   - Every program reads its pair and the bundle again when the files
     change, never only at start, as ADR-0040 has the machine listener
     read its pair.
   - The authority is replaced in three steps, as ADR-0334 replaces a
     key: the new certificate joins the bundle; after every program has
     read it, the `Issuer` signs with the new one; after the longest
     SVID life and the propagation time, the old one leaves the bundle.
4. **What a call carries.** Mutual TLS proves which program calls.
   Where a call speaks for a person, a bot or an installation in an
   organization, it still carries the issuer's token
   ([ADR-0334](./0334-garams-issuer-is-a-standard-oidc-issuer-whose-tokens-name-sub-org-and-aud-and-whose-key-is-replaced-with-two-published.md))
   with `aud` the receiver, and the receiver checks both: the token,
   and that the peer's ID may carry such a token.
   - `serve api` and `serve machine` to the policy service: the
     policy service knows `platform` by the peer's SPIFFE ID, and the
     token whose `sub` is `platform` goes. `GARAM_POLICY_CA_FILE` gives
     way to the trust bundle and the policy service's expected ID.
   - codehub to the policy service: its SVID, and the issuer's token
     for its installation as now.
   - codehub to `/oauth/token` and `/oauth/introspect`: the machine
     listener asks for a client certificate without requiring one and
     verifies one presented against the trust bundle; codehub
     authenticates as RFC 8705's `tls_client_auth`, its client
     registered by `tls_client_auth_san_uri`, its SPIFFE ID. The
     listener keeps its own pair and the root every outside caller pins
     (ADR-0040). codehub's deployment key goes when codehub
     authenticates this way.
   - The record of how a caller authenticated
     ([ADR-0109](./0109-each-machine-callers-last-authentication-by-each-path-is-kept-in-postgres-for-the-g3-gate.md))
     names this one `spiffe`, with the trust domain and the SPIFFE ID.
5. **Words and settings are mvmd ADR 0125's.** A caller authenticated
   this way has the `source` `spiffe`, the `issuer` its trust domain
   and the `name` its SPIFFE ID. The chart's values are
   `spiffe.trustDomain` and `spiffe.bundleFile`, beside each program's
   certificate; the processes read `GARAM_SPIFFE_TRUST_DOMAIN`,
   `GARAM_SPIFFE_BUNDLE_FILE`, `GARAM_SPIFFE_CERT_FILE` and
   `GARAM_SPIFFE_KEY_FILE`, and the policy service the same names
   under `POLICY_SPIFFE_`. A peer is named by its whole SPIFFE ID in a
   setting, never matched by a prefix. An organization's connector
   calls mvmd's node API by its ServiceAccount token (mvmd ADR 0125
   item 3), or by an SVID of the organization's own trust domain where
   the organization sets one there; neither is ours.
6. **Organizations' clusters keep registered keys and short tokens.**
   A connector instance proves the key it registered by
   `private_key_jwt` and holds hourly tokens over server TLS checked
   against the pinned root (ADR-0184, ADR-0192); a bot and a PC present
   their tokens as today. garam asks no organization to run SPIFFE,
   issues no SVID for one, and hands no organization our trust bundle.
7. **What stays and what changes from ADR-0100 and ADR-0102.**

   | Record | Stays | Changes |
   |---|---|---|
   | ADR-0100 | for every caller outside our servers: credentials garam issues or registers, short-lived tokens read with their record on every request, audiences, refresh overlap, the machine listener's pinned root, no per-organization authority | its rule that every machine caller presents a token over TLS that authenticates the server alone, and its retirement of client certificates, no longer reach a program inside our servers |
   | ADR-0102 | the operator's (now the connector's) `private_key_jwt`, its assertion profile, replay and rotation rules, common enrollment and the execution fences | its server TLS alone, for a program inside our servers: codehub proves itself to the token endpoint by its SVID, not by an assertion |
   | ADR-0138 | the five-minute issuer token where a call speaks for a subject, `ApplyEntityChanges` | the platform's own calls present no token; the policy service knows `platform` by the peer's SPIFFE ID |
   | ADR-0192 | decision 5's app keys for every app but a platform app inside our servers | a platform app running inside our servers authenticates by its SVID, and its keys leave the service keys file |

## What this does not decide

- **PostgreSQL and OpenBao.** Whether our programs present their SVIDs
  to the databases and to Transit, where they now present a password or
  a token.
- **The console's and the site's proxy to `serve api`.** It carries the
  browser's session and authenticates no program as itself.
- **A caller of the policy service from outside our servers**, an
  organization's node agent asking the AuthZEN API: garamsh/garam#2948
  decides how it authenticates.
- **codehub run apart from our servers.** It is not a program inside
  them, and a decision for it is a new record.

## Consequences

- A program's identity is a certificate it neither holds nor renews
  itself, read by every party through one bundle; garam's own bearer
  credential between its own processes goes.
- A program refuses a connection from a pod that is not one of ours,
  where today any pod that reached the policy service's address and
  held a `platform` token was `platform`.
- Two mechanisms stand, on two sides of one line: SVIDs inside our
  servers, registered keys and tokens outside. A program's
  configuration says which side each peer is on; none decides it at
  run time.
- An SVID cannot be revoked; a leaked one is good until its end, 24
  hours at most, and taking its ID off every list ends it sooner.
- Whoever may write a `Certificate` in our servers' namespace may be
  any of its programs. That is the set who may already read their
  Secrets.
- Our servers need cert-manager and trust-manager, and the policy
  service and garam's processes need to read their pairs again on
  change.
- A move to SPIRE or to cert-manager's CSI driver changes no program:
  each writes the same files and the same ID shape.

## Signs the decision was wrong

- A program needs to authenticate where a file pair cannot reach it, a
  serverless runtime or a host outside the cluster, so the Workload
  API's SVIDs (SPIRE) were needed after all.
- codehub, or another program of ours, runs apart from our servers'
  cluster often enough that its SVID needs a trust domain of its own
  and federation.
- Programs need JWT-SVIDs to authenticate across a proxy that ends TLS,
  so mutual TLS does not reach the receiver.
- The key in a Secret leaks where a CSI-mounted key would not have,
  so the namespace boundary is not the trust it was taken for.
- Organizations ask to connect by SPIFFE federation rather than by a
  registered key, so item 6's line is in the wrong place.

## Rejected alternatives

| | SPIRE | cert-manager, CSI driver (`csi-driver-spiffe`) | cert-manager, a `Certificate` per program (chosen) |
|---|---|---|---|
| Attests the workload | yes, node and pod | yes, by the pod's service account | no; the namespace's write access is the boundary |
| Private key | in memory, Workload API | on the node, never in a Secret | in the program's Secret |
| JWT-SVID, federation | yes | no | no |
| Runs on our hosts | a server with its datastore and an agent on every node with the host's process namespace | a node plugin on every node, privileged for its mounts | nothing beyond cert-manager and trust-manager |
| Fits the node API's settings | yes, `workloadAPISocket` | yes, `bundleFile` | yes, `bundleFile` |

- **SPIRE.** The full standard, at the price of a stateful server and a
  node agent for four programs in one cluster, and of what none of
  them needs yet: federation and JWT-SVIDs.
- **cert-manager's CSI driver.** Better custody of the key, but its
  node plugin is a privileged container on our hosts, which the
  project's working rules refuse.
- **Keeping garam's tokens between our programs.** What ADR-0100 and
  ADR-0138 built, and what the owner's decision replaces: a bearer
  credential of our own making that any holder can present from
  anywhere.
- **SPIFFE for organizations' clusters as well.** It asks every
  organization to run an issuer for us and to federate with our trust
  domain; a registered key and short tokens ask nothing of them.
- **An ID shape of our own** (`spiffe://<trust domain>/<program>`).
  Shorter, but SPIRE's and the CSI driver's default shape is
  `ns/<namespace>/sa/<service account>`, and keeping it is what lets a
  later move change no program.
