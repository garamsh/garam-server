// A registered bot reads its organization's Cowork and writes in it as
// the organization's people do, through its Cowork tools, and an
// organization narrows that with a forbid (ADR-0295). `document.manage`
// is not a bot's: deleting another's node for good stays a person's.
// Tenant isolation holds the organization boundary.
permit (
  principal is Iam::Bot,
  action in [
    Iam::Action::"document.read",
    Iam::Action::"document.write"
  ],
  resource is Iam::Org
);
