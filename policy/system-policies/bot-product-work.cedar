// A registered bot reads its organization's products, their board and
// the orders they received, and works the board, as the organization's
// people do, and an organization narrows that with a forbid
// (ADR-0275). Which item the bot may act on is the board's own rule:
// the owner of its process or the product's manager. `product.manage`
// is not permitted: making and publishing a product stays a person's.
// Tenant isolation holds the organization boundary.
permit (
  principal is Iam::Bot,
  action in [
    Iam::Action::"product.read",
    Iam::Action::"product.work"
  ],
  resource is Iam::Org
);
