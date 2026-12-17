import { describe, expect, it } from "vitest";

import { grantLines } from "@/app/console/_components/access-reading";

describe("reading access from the root down", () => {
  it("lists the organization first, then project and team, and the stored and system policies last", () => {
    const lines = grantLines([
      { kind: "system-policy", policy: "tenant-isolation" },
      { kind: "permit", policy: "p-ops" },
      { kind: "role-link", role: "admin", path: "team", team: "eng" },
      { kind: "role-link", role: "member", path: "organization" },
      { kind: "role-link", role: "owner", path: "project", project: "web" },
    ]);

    // The keys and slots the panel words in the reader's language
    // (ADR-0256); the English they name is pinned in the catalogue.
    expect(lines.map((line) => [line.key, line.values])).toEqual([
      ["console.access.orgRole", { role: "member" }],
      ["console.access.projectRole", { name: "web", role: "owner" }],
      ["console.access.groupRole", { name: "eng", role: "admin" }],
      ["console.access.systemPolicy", { policy: "tenant-isolation" }],
      ["console.access.permit", { policy: "p-ops" }],
    ]);
  });

  it("keeps the order given inside one scope", () => {
    const lines = grantLines([
      { kind: "guardrail", policy: "p-b" },
      { kind: "role-link", role: "member", path: "team", team: "ops" },
      { kind: "role-link", role: "admin", path: "team", team: "eng" },
    ]);

    expect(lines.map((line) => [line.key, line.values])).toEqual([
      ["console.access.groupRole", { name: "ops", role: "member" }],
      ["console.access.groupRole", { name: "eng", role: "admin" }],
      ["console.access.guardrail", { policy: "p-b" }],
    ]);
  });

  it("names a policy by the name a caller who may read it is given, and carries its text", () => {
    const [named, unnamed] = grantLines([
      {
        kind: "guardrail",
        policy: "p-1",
        name: "no-invites",
        text: "forbid (principal, action, resource);",
      },
      { kind: "guardrail", policy: "p-2" },
    ]);

    expect(named).toMatchObject({
      key: "console.access.guardrail",
      values: { policy: "no-invites" },
      detail: "forbid (principal, action, resource);",
    });
    // The control: a caller refused the read is told the identifier and
    // nothing more.
    expect(unnamed).toEqual({
      scope: "policy",
      key: "console.access.guardrail",
      values: { policy: "p-2" },
    });
  });

  it("says what failed to evaluate, and a question refused without a policy", () => {
    const lines = grantLines([
      { kind: "error", policy: "p-3", error: "type error" },
      { kind: "error", error: "unknown action" },
    ]);

    expect(lines.map((line) => [line.key, line.values])).toEqual([
      [
        "console.access.evaluateFailedNamed",
        { policy: "p-3", error: "type error" },
      ],
      ["console.access.refusedNamed", { error: "unknown action" }],
    ]);
  });

  it("names a failure and a refusal without inventing a message", () => {
    const lines = grantLines([
      { kind: "error", policy: "p-3" },
      { kind: "error" },
    ]);

    expect(lines.map((line) => [line.key, line.values])).toEqual([
      ["console.access.evaluateFailed", { policy: "p-3" }],
      ["console.access.refused", undefined],
    ]);
  });

  it("names a stored policy whose kind is withheld by its identifier alone", () => {
    const lines = grantLines([{ kind: "stored-policy", policy: "p-7" }]);

    expect(lines).toEqual([
      {
        scope: "policy",
        key: "console.access.policy",
        values: { policy: "p-7" },
      },
    ]);
  });
});
