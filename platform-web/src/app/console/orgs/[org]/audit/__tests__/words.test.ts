import { describe, expect, it, vi } from "vitest";

import { eventWords } from "@/app/console/orgs/[org]/audit/_components/words";
import type { AccessLogLine } from "@/features/orgs";
import { translator } from "@/lib/messages";

vi.mock("server-only", () => ({}));

const t = translator("en");

const line = (over: Partial<AccessLogLine>): AccessLogLine => ({
  id: "c1",
  at: "2026-05-02T12:00:00Z",
  who: { kind: "person" },
  kind: "rules",
  event: "rule.activated",
  result: "allowed",
  undoable: false,
  ...over,
});

describe("a line's event in words", () => {
  it.each([
    [{ after: { version: 4 } }, "Applied v4 of a rule"],
    [{}, "Applied a rule"],
    [
      { event: "applyOrgSkill", kind: "skills", after: { version: 3 } },
      "Applied v3 of a skill",
    ],
    [
      { event: "updateOrg", kind: "organization", after: { on: false } },
      "Turned off a setting",
    ],
    [
      {
        event: "rule.rolled-back",
        after: { version: 3 },
        undoes: {
          id: "p1",
          at: "2026-05-02T11:00:00Z",
          event: "rule.activated",
          after: { version: 4 },
        },
      },
      "Undid: Applied v4 of a rule",
    ],
  ] as const)("says %o as %s", (over, said) => {
    expect(eventWords(t, line(over as Partial<AccessLogLine>))).toBe(said);
  });
});
