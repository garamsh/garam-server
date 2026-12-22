import { act, render, screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { OrgShellRead } from "@/app/console/_components/org-shell-read";
import {
  useOrgShell,
  type ShellChats,
} from "@/app/console/_components/org-shell";
import { useOrgRole } from "@/app/console/_components/org-role";
import {
  API_URL,
  acme,
  aliceMembership,
  answerPermissionChecks,
} from "@/testing/mocks/handlers";
import { en } from "@/lib/messages/en";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

const route = vi.hoisted(() => ({ pathname: "/console/orgs/acme" }));

// Thrown in the shape Next.js gives each, digest included, which is
// what tells a redirect apart from a not-found.
vi.mock("next/navigation", () => ({
  usePathname: () => route.pathname,
  notFound: () => {
    throw Object.assign(new Error("NEXT_HTTP_ERROR_FALLBACK;404"), {
      digest: "NEXT_HTTP_ERROR_FALLBACK;404",
    });
  },
  redirect: (url: string) => {
    throw Object.assign(new Error("NEXT_REDIRECT"), {
      digest: `NEXT_REDIRECT;replace;${url};307;`,
    });
  },
}));

function RoleProbe() {
  const role = useOrgRole();
  return <p>{role ? en[`shared.role.${role}`] : "No role"}</p>;
}

function chatsText(chats: ShellChats | null | undefined): string {
  if (!chats) return "Chats: none (-, next -)";
  const rows = chats.rows
    .map((row) => `${row.name}/${row.unread}/${row.last}`)
    .join("; ");
  return `Chats: ${rows || "empty"} (${chats.unread}, next ${chats.next ?? "-"})`;
}

function ShellProbe() {
  const shell = useOrgShell();
  return (
    <>
      <p>Name: {shell?.name ?? "none"}</p>
      <p>Hidden: {shell?.hidden.join(", ") || "none"}</p>
      <p>
        Menu: {shell?.people ?? "-"} people, new bot{" "}
        {String(shell?.may?.createBot)}, invite {String(shell?.may?.invite)}
      </p>
      <p>{chatsText(shell?.chats)}</p>
    </>
  );
}

async function renderRead(pathname = "/console/orgs/acme") {
  route.pathname = pathname;
  const report = await OrgShellRead({ org: Promise.resolve("acme") });
  await act(async () => {
    render(
      <>
        {report}
        <RoleProbe />
        <ShellProbe />
      </>,
    );
  });
}

describe("the caller's role in an organization", () => {
  it("is read from the members list and handed to the shell", async () => {
    await renderRead();

    expect(
      screen.getByText(en[`shared.role.${aliceMembership.role}`]),
    ).toBeInTheDocument();
  });

  it("is not claimed for another organization's pages", async () => {
    // The report names acme; the shell is on globex.
    await renderRead("/console/orgs/globex");

    expect(screen.getByText("No role")).toBeInTheDocument();
  });

  it("is left out when the members list is refused", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json({ message: "forbidden" }, { status: 403 }),
      ),
    );

    await renderRead();

    expect(screen.getByText("No role")).toBeInTheDocument();
  });

  it("is left out when the API does not answer", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () => HttpResponse.error()),
    );

    await renderRead();

    expect(screen.getByText("No role")).toBeInTheDocument();
  });

  it("is left out when the caller is not among the members", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json([
          { ...aliceMembership, userGrn: "grn:root/iam/user/bob" },
        ]),
      ),
    );

    await renderRead();

    expect(screen.getByText("No role")).toBeInTheDocument();
  });

  it("is left out, not a failed page, when the members read errors", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json({ message: "internal" }, { status: 500 }),
      ),
    );

    await renderRead();

    expect(screen.getByText("No role")).toBeInTheDocument();
  });

  it("is left out, not a not-found page, when the members read is 404", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json({ message: "not found" }, { status: 404 }),
      ),
    );

    await renderRead();

    expect(screen.getByText("No role")).toBeInTheDocument();
  });

  it("lets the redirect to sign-in through when the session has ended", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json({ message: "unauthenticated" }, { status: 401 }),
      ),
    );

    // Control for the two above: the one failure that is not the read's
    // own still reaches Next.js.
    await expect(
      OrgShellRead({ org: Promise.resolve("acme") }),
    ).rejects.toMatchObject({
      digest: expect.stringMatching(/^NEXT_REDIRECT;/),
    });
  });
});

describe("the organization's name", () => {
  it("is read from the caller's organizations and handed to the shell", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({ organizations: [{ ...acme, name: "Acme Inc" }] }),
      ),
    );

    await renderRead();

    expect(screen.getByText("Name: Acme Inc")).toBeInTheDocument();
  });

  it("is left out when that list errors", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({ message: "internal" }, { status: 500 }),
      ),
    );

    await renderRead();

    expect(screen.getByText("Name: none")).toBeInTheDocument();
  });
});

describe("the sections the shell leaves out", () => {
  it("are those whose read the server denies, asked in one check", async () => {
    let requests = 0;
    server.use(
      // Counts and falls through to the answer below it.
      http.post(`${API_URL}/v1/orgs/acme/permission-checks`, () => {
        requests += 1;
      }),
      answerPermissionChecks((action) =>
        action === "iam:policy.read" || action === "iam:audit.read"
          ? "deny"
          : "allow",
      ),
    );

    await renderRead();

    expect(screen.getByText("Hidden: permissions, audit")).toBeInTheDocument();
    expect(requests).toBe(1);
  });

  it("keeps a section while one of its reads is allowed", async () => {
    // Places reads operators, agents and apps.
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:operator.read" ? "deny" : "allow",
      ),
    );

    await renderRead();

    expect(screen.getByText("Hidden: none")).toBeInTheDocument();
  });

  it("are none when the check is not answered", async () => {
    server.use(
      http.post(`${API_URL}/v1/orgs/acme/permission-checks`, () =>
        HttpResponse.error(),
      ),
    );

    await renderRead();

    expect(screen.getByText("Hidden: none")).toBeInTheDocument();
  });
});

describe("what the shell reads", () => {
  it("is the organizations, the role, one permission check and the first page of chats, and no object list", async () => {
    const asked: string[] = [];
    server.events.on("request:start", ({ request }) => {
      asked.push(`${request.method} ${new URL(request.url).pathname}`);
    });

    await renderRead();

    expect([...asked].sort()).toEqual([
      "GET /v1/me",
      "GET /v1/orgs",
      "GET /v1/orgs/acme/bots",
      "GET /v1/orgs/acme/chat",
      "GET /v1/orgs/acme/chat/bots",
      "GET /v1/orgs/acme/groups",
      "GET /v1/orgs/acme/members",
      "GET /v1/orgs/acme/registered-bots",
      "POST /v1/orgs/acme/permission-checks",
    ]);
  });
});

const ENG = "grn:acme/iam/group/eng";
const BOT = "grn:acme/iam/registered-bot/helper";

/** The chat of the caller, as the API answers its first page. */
function answerChats(
  chats: Record<string, unknown> | "denied",
  seen: string[] = [],
) {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/chat`, ({ request }) => {
      seen.push(new URL(request.url).search);
      return chats === "denied"
        ? problem(403, "permission_denied", "no")
        : HttpResponse.json(chats as Record<string, unknown>);
    }),
    http.get(`${API_URL}/v1/orgs/acme/groups`, () =>
      HttpResponse.json({
        groups: [
          {
            grn: ENG,
            orgGrn: "grn:root/iam/org/acme",
            name: "Engineers",
            roles: [],
            grants: [],
          },
        ],
      }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
      HttpResponse.json({ bots: [] }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
      HttpResponse.json({ bots: [] }),
    ),
  );
}

describe("the chats the shell reads", () => {
  const sent = {
    id: "m1",
    kind: "chat",
    sender: BOT,
    recipient: aliceMembership.userGrn,
    toGroup: false,
    body: "x".repeat(200),
    sentAt: "2026-12-13T09:00:00Z",
  };

  it("are the first page with each chat's name, unread count and last words, and the total", async () => {
    answerChats({
      conversations: [
        {
          with: ENG,
          group: true,
          unread: 2,
          last: { ...sent, recipient: ENG, toGroup: true, body: "ship it" },
        },
        { with: BOT, group: false, unread: 0, last: sent },
      ],
      nextPageToken: "cursor-2",
      unread: 7,
    });

    await renderRead();

    expect(
      screen.getByText(
        `Chats: Engineers/2/ship it; helper/0/${"x".repeat(80)} (7, next cursor-2)`,
      ),
    ).toBeInTheDocument();
  });

  it("are none, and unread for no one, when the server denies the chat", async () => {
    const asked: string[] = [];
    answerChats({ conversations: [], unread: 0 }, asked);
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:chat.read" ? "deny" : "allow",
      ),
    );

    await renderRead();

    expect(screen.getByText("Hidden: chat")).toBeInTheDocument();
    expect(screen.getByText("Chats: none (-, next -)")).toBeInTheDocument();
    expect(asked, "a denied chat is not read").toEqual([]);
  });

  it("are none, not an empty list, when the read is refused or never answered", async () => {
    answerChats("denied");
    await renderRead();
    expect(screen.getByText("Chats: none (-, next -)")).toBeInTheDocument();
  });

  it("are none, not a failed page, when the API does not answer", async () => {
    answerChats({ conversations: [], unread: 0 });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat`, () => HttpResponse.error()),
    );
    await renderRead();
    expect(screen.getByText("Chats: none (-, next -)")).toBeInTheDocument();
  });

  it("keep their names where a list of names was refused: the GRN's last segment", async () => {
    answerChats({
      conversations: [{ with: BOT, group: false, unread: 1 }],
      unread: 1,
    });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
        HttpResponse.json({ message: "no" }, { status: 403 }),
      ),
    );

    await renderRead();

    expect(
      screen.getByText("Chats: helper/1/null (1, next -)"),
    ).toBeInTheDocument();
  });
});

describe("what the menu's own rows are told", () => {
  it("hands over the member count and what the server allows", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.create" ? "deny" : "allow",
      ),
    );

    await renderRead();

    expect(
      screen.getByText("Menu: 1 people, new bot false, invite true"),
    ).toBeInTheDocument();
  });
});
