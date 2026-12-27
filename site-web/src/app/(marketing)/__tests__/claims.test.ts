import { existsSync, readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

type Fact =
  | { kind: "path"; path: string; exists: boolean }
  | { kind: "migration"; table: string }
  | { kind: "adr"; id: string; status: string };

type Claim = {
  /** Verbatim as the page states it; line wraps are ignored. */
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
    prose: ["Make bots on your PC and work together with them."],
    pinned: [
      {
        file: UNIT_TEST,
        text: "Make bots on your PC and work together with them.",
      },
    ],
    facts: [
      // A bot made on a PC joins an organization's work by registering
      // with it.
      { kind: "adr", id: "0249", status: "accepted" },
      { kind: "path", path: "platform/internal/registration", exists: true },
      // The app that makes it is what the one button reaches.
      {
        kind: "path",
        path: "site-web/src/app/(marketing)/download/page.tsx",
        exists: true,
      },
    ],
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
    // The page's one sentence is `lib/pitch.ts`'s, which the page draws.
    const page = ["src/app/(marketing)/page.tsx", "src/lib/pitch.ts"]
      .map((file) => readFileSync(path.join(WEB_ROOT, file), "utf8"))
      .join("\n");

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
