import { existsSync, readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

type Fact =
  | { kind: "path"; path: string; exists: boolean }
  | { kind: "migration"; table: string }
  | { kind: "adr"; id: string; status: string };

type Claim = {
  /** Verbatim as page.tsx states it; line wraps are ignored. */
  prose: string[];
  /** The same claim as the page's tests pin it: site-relative file and text. */
  pinned: { file: string; text: string }[];
  /** The repository facts the claim stands on. */
  facts: Fact[];
};

const UNIT_TEST = "src/app/(marketing)/__tests__/page.test.tsx";

/**
 * The landing page's existence-claims — what it says exists and what it
 * says does not — each bound to the repository facts that make it true
 * (issue #193). Three drifts fail here: the page stops saying a claim,
 * the page's own tests stop pinning it, or the facts stop holding. A
 * claim with no checkable fact does not belong in this table; name it
 * in the pull request that changes it instead.
 */
const CLAIMS: Claim[] = [
  {
    prose: ["A bot has an identity of its own"],
    pinned: [],
    facts: [
      { kind: "path", path: "platform/internal/bot", exists: true },
      { kind: "migration", table: "agents" },
    ],
  },
  {
    prose: ["is a subject of the same policies"],
    pinned: [],
    facts: [{ kind: "adr", id: "0024", status: "accepted" }],
  },
  {
    prose: [
      "Invitation, not signup",
      "An organization grows by invitation, never by open signup.",
    ],
    pinned: [{ file: UNIT_TEST, text: "Invitation, not signup" }],
    facts: [
      { kind: "path", path: "platform/internal/org", exists: true },
      { kind: "migration", table: "invitations" },
    ],
  },
  {
    prose: ["Groups bundle people; a project holds a unit of work."],
    pinned: [],
    facts: [
      { kind: "migration", table: "groups" },
      { kind: "migration", table: "projects" },
    ],
  },
  {
    prose: [
      "IAM-style documents, stored per organization and versioned append-only.",
    ],
    pinned: [],
    facts: [
      { kind: "path", path: "policy/crates/grant", exists: true },
      {
        kind: "path",
        path: "policy/migrations/000001_policies.up.sql",
        exists: true,
      },
    ],
  },
  {
    prose: [
      "In the console today",
      "The organizations you belong to, and for each one its teams, people, bots, projects, places, permissions, and settings.",
    ],
    pinned: [],
    facts: [
      "teams",
      "people",
      "agents",
      "projects",
      "places",
      "permissions",
      "settings",
    ].map((section) => ({
      kind: "path" as const,
      path: `platform-web/src/app/console/orgs/[org]/${section}`,
      exists: true,
    })),
  },
];

const REPO_ROOT = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../../..",
);
const WEB_ROOT = path.join(REPO_ROOT, "site-web");

function checkFact(fact: Fact): string | null {
  switch (fact.kind) {
    case "path": {
      const found = existsSync(path.join(REPO_ROOT, fact.path));
      return found === fact.exists
        ? null
        : `${fact.path} ${fact.exists ? "no longer exists" : "exists now"}`;
    }
    case "migration": {
      const creates = readdirSync(path.join(REPO_ROOT, "platform/migrations"))
        .filter((file) => file.endsWith(".up.sql"))
        .some((file) =>
          new RegExp(`\\b${fact.table}\\b`).test(
            readFileSync(
              path.join(REPO_ROOT, "platform/migrations", file),
              "utf8",
            ),
          ),
        );
      return creates ? null : `no migration names ${fact.table}`;
    }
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
  it("states each claim in the page's own words", () => {
    const page = readFileSync(
      path.join(WEB_ROOT, "src/app/(marketing)/page.tsx"),
      "utf8",
    ).replace(/\s+/g, " ");

    for (const claim of CLAIMS) {
      for (const fragment of claim.prose) {
        expect(page, `the page no longer says: ${fragment}`).toContain(
          fragment,
        );
      }
    }
  });

  it("pins each claim in the page's tests as the table records it", () => {
    for (const claim of CLAIMS) {
      for (const { file, text } of claim.pinned) {
        const spec = readFileSync(path.join(WEB_ROOT, file), "utf8");

        expect(spec, `${file} no longer pins: ${text}`).toContain(text);
      }
    }
  });

  it("holds each claim's facts in the repository", () => {
    for (const claim of CLAIMS) {
      for (const fact of claim.facts) {
        const drift = checkFact(fact);

        expect(
          drift,
          `the claim "${claim.prose[0]}" drifted: ${drift ?? ""}`,
        ).toBeNull();
      }
    }
  });
});
