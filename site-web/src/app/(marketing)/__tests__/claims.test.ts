import { existsSync, readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

type Fact =
  { kind: "path"; path: string } | { kind: "adr"; id: string; status: string };

/**
 * What the landing page says exists, each with the repository facts that
 * make it true (issue #193). A fact that stops holding fails here, and
 * the sentence in `_components/landing/words.ts` is read again. A claim
 * with no checkable fact does not belong in this table: what the desktop
 * app does is another repository's, so the pull request names it.
 */
const CLAIMS: { claim: string; facts: Fact[] }[] = [
  {
    claim: "Make bots on your PC and work together with them.",
    facts: [
      // A bot made on a PC joins an organization's work by registering
      // with it, and the app that makes it is what the button reaches.
      { kind: "adr", id: "0249", status: "accepted" },
      { kind: "path", path: "platform/internal/registration" },
      {
        kind: "path",
        path: "site-web/src/app/(marketing)/download/page.tsx",
      },
    ],
  },
  {
    claim: "garam.sh keeps an organization's chats, messages and mail.",
    facts: [
      { kind: "adr", id: "0425", status: "accepted" },
      { kind: "path", path: "platform/internal/chat" },
      { kind: "path", path: "platform/internal/message" },
      { kind: "path", path: "platform/internal/mail" },
    ],
  },
  {
    claim: "garam.sh keeps Cowork documents, and no model keys.",
    facts: [
      { kind: "path", path: "platform/internal/document" },
      {
        kind: "path",
        path: "platform/migrations/000158_drop_model_keys.up.sql",
      },
    ],
  },
  {
    claim: "An organization limits who can chat with its bots.",
    facts: [{ kind: "path", path: "platform/internal/bot/reach.go" }],
  },
  {
    claim: "Changes to permissions and refusals are recorded.",
    facts: [
      { kind: "adr", id: "0148", status: "accepted" },
      { kind: "path", path: "platform/internal/audit" },
    ],
  },
  {
    claim: "Details are in the privacy policy.",
    facts: [
      { kind: "path", path: "site-web/src/app/privacy/page.tsx" },
      { kind: "path", path: "site-web/src/app/privacy/ko" },
    ],
  },
];

const REPO_ROOT = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../../..",
);

function checkFact(fact: Fact): string | null {
  switch (fact.kind) {
    case "path":
      return existsSync(path.join(REPO_ROOT, fact.path))
        ? null
        : `${fact.path} no longer exists`;
    case "adr": {
      const file = readdirSync(
        path.join(REPO_ROOT, "docs/architecture/adr"),
      ).find((entry) => entry.startsWith(`${fact.id}-`));
      if (!file) return `ADR-${fact.id} does not exist`;
      const status = readFileSync(
        path.join(REPO_ROOT, "docs/architecture/adr", file),
        "utf8",
      )
        .split("\n")
        .find((line) => line.startsWith("> Status:"));
      return status?.startsWith(`> Status: ${fact.status}`)
        ? null
        : `ADR-${fact.id} status is "${status ?? "missing"}", expected "${fact.status}"`;
    }
  }
}

describe("landing page existence claims", () => {
  it.each(CLAIMS)("holds the facts under: $claim", ({ facts }) => {
    expect(facts.map(checkFact).filter((drift) => drift !== null)).toEqual([]);
  });
});
