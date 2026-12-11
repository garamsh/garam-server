import { existsSync, readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

type Fact =
  | { kind: "path"; path: string; exists: boolean }
  | { kind: "migration"; table: string }
  | { kind: "adr"; id: string; status: string }
  /** A file under the repository states it; line wraps are ignored. */
  | { kind: "text"; path: string; text: string };

type Claim = {
  /** Verbatim as page.tsx states it; line wraps are ignored. */
  prose: string[];
  /** The same claim as the page's tests pin it: site-relative file and text. */
  pinned: { file: string; text: string }[];
  /** The repository facts the claim stands on. */
  facts: Fact[];
};

const UNIT_TEST = "src/app/(marketing)/__tests__/page.test.tsx";
const DESKTOP_TEST = "src/app/(marketing)/desktop/__tests__/page.test.tsx";
const E2E_SPEC = "e2e/public.spec.ts";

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
    prose: ["an agent already has an identity"],
    pinned: [],
    facts: [
      { kind: "path", path: "platform/internal/agent", exists: true },
      { kind: "migration", table: "agents" },
    ],
  },
  {
    prose: ["is a subject of the same policies"],
    pinned: [],
    facts: [{ kind: "adr", id: "0024", status: "accepted" }],
  },
  {
    prose: ["exchanges messages on a listener of its own"],
    pinned: [],
    facts: [
      { kind: "path", path: "platform/internal/machine", exists: true },
      { kind: "path", path: "platform/internal/machineapi", exists: true },
      { kind: "migration", table: "messages" },
    ],
  },
  {
    prose: [
      "the adapter that would run beside it is not built.",
      "the adapter that would run beside the agent",
    ],
    pinned: [
      { file: UNIT_TEST, text: "the adapter that would run beside the agent" },
    ],
    facts: [{ kind: "path", path: "platform/internal/adapter", exists: false }],
  },
  {
    prose: ["The listener and the message queue are built."],
    pinned: [],
    facts: [
      { kind: "path", path: "platform/internal/machine", exists: true },
      { kind: "path", path: "platform/internal/machineapi", exists: true },
      { kind: "path", path: "platform/internal/message", exists: true },
      { kind: "migration", table: "messages" },
    ],
  },
  {
    prose: ["Reachable, not yet watched", "any way to watch one work"],
    pinned: [
      { file: E2E_SPEC, text: "Reachable, not yet watched" },
      { file: UNIT_TEST, text: "Reachable, not yet watched" },
    ],
    facts: [
      // Watching's two ends are a console route and the adapter
      // (overview.md §Out of scope); garam's half,
      // platform/internal/watch, is built and is not what this claim is
      // about. The console's half is a route that watches one agent. An
      // agent's own page now exists and shows what was requested and
      // reported (ADR-0075) but watches nothing, so the path standing
      // for this claim is a watch below it.
      {
        kind: "path",
        path: "platform-web/src/app/console/orgs/[org]/agents/[agent]/watch",
        exists: false,
      },
      { kind: "path", path: "platform/internal/adapter", exists: false },
    ],
  },
  {
    prose: [
      "a policy attached to it narrows that with a Deny, and no policy widens it past the organization (ADR-0024)",
    ],
    pinned: [],
    facts: [{ kind: "adr", id: "0024", status: "accepted" }],
  },
  {
    prose: ["ADR-0012"],
    pinned: [],
    facts: [{ kind: "adr", id: "0012", status: "accepted" }],
  },
  {
    prose: ["ADR-0013"],
    pinned: [],
    facts: [{ kind: "adr", id: "0013", status: "accepted" }],
  },
  {
    prose: ["ADR-0014"],
    pinned: [],
    facts: [{ kind: "adr", id: "0014", status: "accepted" }],
  },
  {
    prose: [
      "all carry a GRN",
      "One name shape, five segments",
      "A GRN names every resource in the system.",
    ],
    pinned: [{ file: UNIT_TEST, text: "One name shape, five segments" }],
    facts: [
      { kind: "path", path: "lib/grn", exists: true },
      { kind: "path", path: "docs/architecture/grn-model.md", exists: true },
    ],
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
      "The organizations you belong to, and for each one its teams, people, bots, projects, places, app access, permissions, and settings.",
    ],
    pinned: [],
    facts: [
      "teams",
      "people",
      "agents",
      "projects",
      "places",
      "consents",
      "permissions",
      "settings",
    ].map((section) => ({
      kind: "path" as const,
      path: `platform-web/src/app/console/orgs/[org]/${section}`,
      exists: true,
    })),
  },
];

const HUB = "docs/architecture/desktop-hub.md";
const APP = "docs/architecture/desktop-app.md";
const ADR_0219 =
  "docs/architecture/adr/0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md";
const PACKAGING = "packaging/README.md";

/**
 * The desktop release page's existence claims (#2447), each bound to the
 * garam-desktop code that builds it and the document that says how. The
 * install commands are bound to packaging/README.md, which states them.
 */
const DESKTOP_CLAIMS: Claim[] = [
  {
    prose: ["No account, no organization."],
    pinned: [],
    facts: [
      {
        kind: "text",
        path: "garam-desktop/frontend/src/App.tsx",
        text: "The chat needs no account.",
      },
    ],
  },
  {
    prose: ["Nothing is published yet: you build the package from the source."],
    pinned: [],
    facts: [
      {
        kind: "text",
        path: APP,
        text: "Nothing is publicly distributed until the owner says so",
      },
    ],
  },
  {
    prose: [
      "The app keeps the records you and your bots share in one database on this PC.",
    ],
    pinned: [],
    facts: [
      { kind: "path", path: "garam-desktop/internal/store", exists: true },
      { kind: "text", path: HUB, text: "over one SQLite database" },
    ],
  },
  {
    prose: [
      "a product, its processes and its items never say which one is a bot.",
    ],
    pinned: [],
    facts: [
      {
        kind: "text",
        path: HUB,
        text: "no product, process, item or picker view shows whether a participant is a person or a bot",
      },
    ],
  },
  {
    prose: ["Create a bot from a name and a SOUL, its standing instructions."],
    pinned: [{ file: DESKTOP_TEST, text: "Bots with a SOUL" }],
    facts: [
      {
        kind: "path",
        path: "garam-desktop/internal/participant",
        exists: true,
      },
      { kind: "text", path: HUB, text: "creates a bot from a name and a SOUL" },
    ],
  },
  {
    prose: ["It keeps its own memory on its own data volume"],
    pinned: [],
    facts: [{ kind: "text", path: HUB, text: "own memory on its data volume" }],
  },
  {
    prose: ["works one task at a time in a bubblewrap and Landlock sandbox"],
    pinned: [],
    facts: [
      { kind: "text", path: HUB, text: "gives a bot one task at a time" },
      { kind: "path", path: "bot/pkg/hostworkspace", exists: true },
      { kind: "adr", id: "0220", status: "accepted" },
    ],
  },
  {
    prose: ["the helpers it starts act with its authority and no other."],
    pinned: [],
    facts: [
      { kind: "text", path: HUB, text: "with its authority and no other" },
    ],
  },
  {
    prose: [
      "Chat with a bot and it wakes at once with a task, whose result comes back as its reply; a reply to you is a desktop notification.",
      "Mail piles up in an inbox, the bot's or yours, and wakes nobody.",
    ],
    pinned: [],
    facts: [
      { kind: "path", path: "garam-desktop/internal/message", exists: true },
      {
        kind: "text",
        path: ADR_0219,
        text: "A task's result is the reply in the conversation that started it.",
      },
      {
        kind: "text",
        path: HUB,
        text: "A person is notified once for each chat a bot sends them, a task's reply among them",
      },
      { kind: "text", path: ADR_0219, text: "wakes and notifies nobody" },
    ],
  },
  {
    prose: [
      "Every message and wake passes one check.",
      "A reply, a hand-off along a process path, and a message between a group's lead and its members go through; anything else between bots waits for your grant.",
      "A switch turns bot-to-bot talk off, and by default a wake chain stops at 8 deep or 32 wakes.",
    ],
    pinned: [],
    facts: [
      { kind: "path", path: "garam-desktop/internal/permission", exists: true },
      { kind: "text", path: ADR_0219, text: "the bot-to-bot switch is off" },
      {
        kind: "text",
        path: ADR_0219,
        text: "a wake chain at most 8 deep and 32 wakes long",
      },
    ],
  },
  {
    prose: [
      "A product has a manager: a person, a bot or a group, which acts through its lead.",
      "an item handed to several of them splits into sub-items, which join again once all are done.",
    ],
    pinned: [],
    facts: [
      { kind: "path", path: "garam-desktop/internal/product", exists: true },
      { kind: "text", path: HUB, text: "Several make a sub-item in each" },
      {
        kind: "text",
        path: HUB,
        text: "A parent whose sub-items are all done is open again in its own process",
      },
    ],
  },
  {
    prose: [
      "Connect GitHub with one button: you approve a code on GitHub, the token stays in the Secret Service keyring",
      "call GitHub's remote MCP server through the app.",
      "Adding an MCP server by hand is an advanced option.",
    ],
    pinned: [],
    facts: [
      {
        kind: "path",
        path: "garam-desktop/internal/connectors/oauth",
        exists: true,
      },
      {
        kind: "path",
        path: "garam-desktop/internal/connectors/keyring",
        exists: true,
      },
      { kind: "text", path: HUB, text: "A Connect GitHub button" },
      { kind: "text", path: HUB, text: "https://api.githubcopilot.com/mcp/" },
      {
        kind: "text",
        path: HUB,
        text: "Adding a server by hand sits under an advanced option",
      },
    ],
  },
  {
    prose: [
      "Documents in Markdown, HTML or plain text that you and your bots read and write, their HTML kept to an allowlist and shown in a sandboxed frame.",
      "An automation sends a bot a chat on a schedule, in your local time.",
    ],
    pinned: [],
    facts: [
      { kind: "path", path: "garam-desktop/internal/document", exists: true },
      { kind: "adr", id: "0221", status: "accepted" },
      { kind: "path", path: "garam-desktop/internal/automation", exists: true },
      { kind: "text", path: HUB, text: "in the computer's local time" },
    ],
  },
  {
    prose: ["In this release the only person is you, the PC&rsquo;s user."],
    pinned: [],
    facts: [
      {
        kind: "text",
        path: HUB,
        text: "The one person is the owner, the local operating-system user.",
      },
    ],
  },
  {
    prose: [
      "Your bots run Claude Code, so they need a Claude sign-in, which you give them from the app.",
    ],
    pinned: [],
    facts: [
      {
        kind: "path",
        path: "garam-desktop/frontend/src/ClaudeLogin.tsx",
        exists: true,
      },
      { kind: "text", path: PACKAGING, text: "the `claude-code` adapter" },
    ],
  },
  {
    prose: [
      "The garam package carries the desktop app, garam's host connector and the garam-bot daemon together, for x86-64 Linux with GTK 4, WebKitGTK 6.0 and libsoup 3.",
    ],
    pinned: [],
    facts: [
      { kind: "text", path: "packaging/nfpm.yaml", text: "arch: amd64" },
      {
        kind: "text",
        path: "packaging/nfpm.yaml",
        text: "- libwebkitgtk-6.0-4",
      },
      { kind: "adr", id: "0217", status: "accepted" },
    ],
  },
  {
    prose: [
      "git clone https://github.com/garamsh/garam.git\\ncd garam\\nmake package",
      "On Arch,",
      "builds the Arch package alone.",
    ],
    pinned: [{ file: DESKTOP_TEST, text: "make package" }],
    facts: [
      { kind: "text", path: "Makefile", text: "package: package-arch" },
      {
        kind: "text",
        path: PACKAGING,
        text: "`make package` writes the three into `packaging/out/dist/`.",
      },
      {
        kind: "text",
        path: PACKAGING,
        text: "`make package-arch` builds `packaging/out/dist/garam-<ver>-x86_64.pkg.tar.zst` alone",
      },
    ],
  },
  ...[
    "sudo apt install ./packaging/out/dist/*.deb",
    "sudo dnf install ./packaging/out/dist/*.rpm",
    "sudo pacman -U ./packaging/out/dist/*.pkg.tar.zst",
  ].map((command) => ({
    prose: [command],
    pinned: [{ file: DESKTOP_TEST, text: command }],
    facts: [{ kind: "text" as const, path: PACKAGING, text: command }],
  })),
  ...[
    "sudo apt remove garam",
    "sudo dnf remove garam",
    "sudo pacman -R garam",
  ].map((command) => ({
    prose: [command],
    pinned: [],
    facts: [{ kind: "text" as const, path: PACKAGING, text: command }],
  })),
  {
    prose: [
      "a first install needs no systemctl command.",
      "garam-bot-daemon.service",
      "garam-connector.service",
    ],
    pinned: [],
    facts: [
      {
        kind: "text",
        path: "packaging/postinstall.sh",
        text: "systemctl enable --now garam-bot-daemon.service garam-connector.service",
      },
      {
        kind: "text",
        path: PACKAGING,
        text: "It makes the accounts and groups the connector and the daemon need",
      },
    ],
  },
  {
    prose: [
      "Where the daemon does not yet admit your account, the app offers to allow it and asks for your password once.",
    ],
    pinned: [],
    facts: [
      {
        kind: "text",
        path: APP,
        text: "the page offers to allow the account",
      },
      { kind: "text", path: APP, text: "which asks for a password once" },
    ],
  },
  {
    prose: [
      "The package recommends bubblewrap, which the sandbox a bot works in needs.",
    ],
    pinned: [],
    facts: [
      {
        kind: "text",
        path: PACKAGING,
        text: "It recommends bubblewrap, which that sandbox needs.",
      },
    ],
  },
  {
    prose: [
      "packages where they are installed, and is removed by its one name.",
    ],
    pinned: [],
    facts: [
      {
        kind: "text",
        path: PACKAGING,
        text: "It replaces any of the three separate packages already installed",
      },
    ],
  },
  {
    prose: ["blob/dev/packaging/README.md"],
    pinned: [{ file: DESKTOP_TEST, text: "blob/dev/packaging/README.md" }],
    facts: [{ kind: "path", path: PACKAGING, exists: true }],
  },
];

/** Each page whose claims are bound, and the table that binds them. */
const PAGES = [
  { file: "src/app/(marketing)/page.tsx", claims: CLAIMS },
  { file: "src/app/(marketing)/desktop/page.tsx", claims: DESKTOP_CLAIMS },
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
    case "text": {
      const file = path.join(REPO_ROOT, fact.path);
      if (!existsSync(file)) return `${fact.path} does not exist`;
      const content = readFileSync(file, "utf8").replace(/\s+/g, " ");
      return content.includes(fact.text)
        ? null
        : `${fact.path} no longer says: ${fact.text}`;
    }
  }
}

describe("landing page existence claims", () => {
  it("states each claim in the page's own words", () => {
    for (const { file, claims } of PAGES) {
      const page = readFileSync(path.join(WEB_ROOT, file), "utf8").replace(
        /\s+/g,
        " ",
      );

      for (const claim of claims) {
        for (const fragment of claim.prose) {
          expect(page, `${file} no longer says: ${fragment}`).toContain(
            fragment,
          );
        }
      }
    }
  });

  it("pins each claim in the page's tests as the table records it", () => {
    for (const { claims } of PAGES) {
      for (const claim of claims) {
        for (const { file, text } of claim.pinned) {
          const spec = readFileSync(path.join(WEB_ROOT, file), "utf8");

          expect(spec, `${file} no longer pins: ${text}`).toContain(text);
        }
      }
    }
  });

  it("holds each claim's facts in the repository", () => {
    for (const { claims } of PAGES) {
      for (const claim of claims) {
        for (const fact of claim.facts) {
          const drift = checkFact(fact);

          expect(
            drift,
            `the claim "${claim.prose[0]}" drifted: ${drift ?? ""}`,
          ).toBeNull();
        }
      }
    }
  });
});
