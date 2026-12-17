# ADR 0121: garam drops the retired certificate authorities and the deletion preview stops naming one

> Status: accepted
> Date: 2026-11-29

Drafted for #1630, for which ADR-0118's follow-up reserved this number.
ADR-0118 retired the certificate path and kept every row of
`certificate_authorities`, unread, "until the owner decides their drop".
The owner decided it on #1630, to be applied once a release has run
without the path. The one read left of the table is the organization
deletion preview's presence check
([ADR-0065](./0065-garam-states-what-deleting-an-organization-destroys-before-the-act.md)).

## Context

- **Nothing signs with the rows.** Since ADR-0118 garam issues, renews
  and accepts no machine certificate, and no code opens a row's sealed
  key. The table is read for one boolean, `certificateAuthority`, on
  `getOrgDeletionPreview`.
- **The rows are the last place the sealed authority keys live.** A
  database dump still carries them under the key-encryption key, which
  ADR-0118 named as a consequence it accepted for the window.
- **A dropped row cannot be made again.** Each holds a private key
  sealed under the key-encryption key, and garam has no import, restore
  or recreate route, so the drop is the one step of the retirement that
  is not recoverable from garam.
- **The field's meaning goes with the table.** `certificateAuthority`
  warned that deleting an organization destroys a key nothing restores.
  Once the table is gone it is false for every organization, and a
  field that cannot be true states nothing.

## Decision

1. **Migration 000095 drops `certificate_authorities`.** It has no down
   file. A down that recreated the table empty would restore a name and
   none of what it held, and a rollback past this version restores the
   schema from the backup taken before it ran. The drop is `IF EXISTS`,
   because a rollback passes this version with nothing to run and
   applying it again must find the table already gone. Migration 000059
   and its test stay as they were: they run against a schema migrated
   only to 000058 and 000059, where the table still exists.
2. **The deletion preview drops `certificateAuthority`.** The answer is
   `counts` alone. The field is removed from the specification, both
   SDKs, the CLI's columns and the console, rather than kept as a
   constant `false`, because a client written against a constant would
   have to be changed again when the constant is finally removed, and
   ADR-0049 promises no client a field across versions.
3. **The browser-facing listener loses `AuthorityReader`.** It was the
   seam through which that listener read a table owned by no domain it
   holds, and with the table gone nothing is left to read. The
   composition root's `authorityPresence` adapter and the organization
   store's `HoldsCertificateAuthority` read go with it.
4. **The console's deletion dialog drops the banner** that said an
   organization's certificate authority goes too. The count list is
   unchanged. No screen gains a design: a block of the existing dialog
   is removed.
5. **ADR-0118's kept-rows clause is superseded by this decision.** The
   rest of ADR-0118 stands.
6. **The pull request that carries this is not merged until the
   Garam PM has confirmed that the production deployment ran a release
   without the certificate path, with no restart or error traced to
   it, since 2026-10-20.** That is the gate #1630 set; the migration
   is the one step that cannot be undone from garam.
7. **The migration takes version 000095 and merges after the pull
   request that took 000094.** golang-migrate applies a version lower
   than one already applied on a database never, so a lower version
   merged later would be skipped silently.

## Consequences

- A database dump carries no sealed authority key. The key-encryption
  key stays in use for message signing
  ([ADR-0104](./0104-message-signing-keys-may-be-held-by-an-openbao-transit-provider-and-the-file-key-encryption-key-stays-the-default.md)).
- `getOrgDeletionPreview` answers a smaller object. A client reading
  `certificateAuthority` reads it as absent.
- The browser-facing listener's seams are the two it asks the policy
  service through.
- Deleting an organization takes one cascade fewer.
- The drill recorded on #486 can no longer be repeated: the row it
  restored is not kept.

## Signs the decision was wrong

- A caller authenticates by certificate after the migration runs: the
  gate's evidence was a window, and an authority's rows are not
  recoverable except from the backup taken before it.
- A tool outside garam reads `certificateAuthority` and breaks on its
  absence rather than reading it as false.
- A later decision needs an authority per organization again: it
  creates the table anew and does not restore this one.

## Rejected alternatives

- **Keep `certificateAuthority` as a constant `false`.** It states
  nothing, and every client keeps a branch that cannot run.
- **Write a down migration that recreates the table empty.** It would
  make a rollback look possible while restoring nothing the rows held.
- **Keep the table indefinitely.** The owner decided its drop, and each
  release the table stays is a dump that carries sealed keys nothing
  uses.
