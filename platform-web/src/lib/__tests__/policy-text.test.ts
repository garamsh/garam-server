import { describe, expect, it } from "vitest";

import { actionsNamed, unaskedIn } from "../policy-text";

const text = `permit (principal, action in [
  Iam::Action::"org.update", Iam :: Action :: "org.edit",
  Iam::Action::"org.edit", Iam::Action::"org.*", Iam::Action::"role-owner"
], resource);`;

describe("the actions a rule's text names", () => {
  it("are said as the catalogue says them, once each", () => {
    expect(actionsNamed(text)).toEqual([
      "iam:org.update",
      "iam:org.edit",
      "iam:org.*",
      "iam:role-owner",
    ]);
  });

  it("leaves those the server does not ask, and no group or role", () => {
    expect(unaskedIn(text, ["iam:org.update"])).toEqual(["iam:org.edit"]);
  });

  it("leaves a divided name, which says its parts", () => {
    expect(unaskedIn(text, ["iam:org.edit"])).toEqual([]);
  });

  it("says nothing where the server's list was not read", () => {
    expect(unaskedIn(text, [])).toEqual([]);
  });
});
