import { screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import RegisteredBotPage from "@/app/console/orgs/[org]/registered-bots/[bot]/page";
import RegisteredBotsPage from "@/app/console/orgs/[org]/registered-bots/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

import { ACTIVE, INVITED, REQUESTED } from "./fixtures";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  usePathname: () => "/console/orgs/acme/registered-bots",
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
}));

const MEMBERS = [
  {
    userGrn: "grn:root/iam/user/ada",
    nickname: "Ada",
    role: "member",
    since: "2026-01-01T00:00:00Z",
  },
];

function answer(bots: unknown[], may: "allow" | "deny" = "allow") {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/bot-registrations`, () =>
      HttpResponse.json({ bots }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/members`, () =>
      HttpResponse.json(MEMBERS),
    ),
    answerPermissionChecks(() => may),
  );
}

const renderList = () =>
  renderServerComponent(
    RegisteredBotsPage({ params: Promise.resolve({ org: "acme" }) }),
    { wrapper: TooltipProvider },
  );
const renderOne = (bot: string) =>
  renderServerComponent(
    RegisteredBotPage({ params: Promise.resolve({ org: "acme", bot }) }),
    { wrapper: TooltipProvider },
  );

describe("the registered bots list", () => {
  it("splits active bots from requests and invitations", async () => {
    answer([ACTIVE, REQUESTED, INVITED]);
    await renderList();

    expect(
      screen.getByRole("region", { name: /Registered/ }),
    ).toHaveTextContent("Rex");
    const open = screen.getByRole("region", {
      name: /Requests and invitations/,
    });
    expect(open).toHaveTextContent("Ivy");
    expect(open).toHaveTextContent("Kit");
    expect(
      screen.getByRole("button", { name: "Invite a member's bot" }),
    ).toBeInTheDocument();
  });

  it("offers no invitation where the server denies iam:bot.register", async () => {
    answer([ACTIVE], "deny");
    await renderList();

    expect(screen.queryByRole("button", { name: /Invite/ })).toBeNull();
  });

  it("says why no one can be invited when the members could not be read", async () => {
    answer([ACTIVE]);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json({ kind: "unavailable" }, { status: 503 }),
      ),
    );
    await renderList();

    expect(screen.getByText(/no one can be invited now/)).toBeInTheDocument();
  });

  it("says a refusal, never an empty list", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bot-registrations`, () =>
        HttpResponse.json({ kind: "permission_denied" }, { status: 403 }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json(MEMBERS),
      ),
      answerPermissionChecks(() => "allow"),
    );
    await renderList();

    expect(
      screen.getByText("You cannot read this organization's registered bots."),
    ).toBeInTheDocument();
    expect(screen.queryByText(/No bot is registered/)).toBeNull();
  });

  it("is in Korean when the request is", async () => {
    language.value = "ko";
    try {
      answer([ACTIVE]);
      await renderList();
      expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
        "등록된 봇",
      );
    } finally {
      language.value = "en";
    }
  });
});

describe("one registration", () => {
  it("shows the SOUL, the place and the decisions to an administrator", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/registered-bots/ivy`, () =>
        HttpResponse.json(REQUESTED),
      ),
      answerPermissionChecks(() => "allow"),
    );
    await renderOne("ivy");

    expect(screen.getByText("Answer in Korean.")).toBeInTheDocument();
    expect(screen.getByText("SOUL version 4")).toBeInTheDocument();
    expect(
      screen.getByText(/only the organization's admins can enter/),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("button", { name: "Accept bot" }),
    ).toBeInTheDocument();
  });

  it("offers no decision where the server denies iam:bot.register", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/registered-bots/ivy`, () =>
        HttpResponse.json(REQUESTED),
      ),
      answerPermissionChecks(() => "deny"),
    );
    await renderOne("ivy");

    expect(screen.queryByRole("button", { name: "Accept bot" })).toBeNull();
  });

  it("gives the bot's owner the end of the registration and no one else who decides nothing (ADR-0309)", async () => {
    const mine = {
      ...ACTIVE,
      owner: { grn: "grn:root/iam/user/alice", name: "Alice" },
    };
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/registered-bots/rex`, () =>
        HttpResponse.json(mine),
      ),
      answerPermissionChecks(() => "deny"),
    );
    await renderOne("rex");

    expect(screen.getByText(/Owner: Alice/)).toBeInTheDocument();
    expect(
      await screen.findByRole("button", { name: "End registration" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Accept bot" })).toBeNull();
  });

  it("offers a reader who is neither owner nor administrator no end", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/registered-bots/rex`, () =>
        HttpResponse.json(ACTIVE),
      ),
      answerPermissionChecks(() => "deny"),
    );
    await renderOne("rex");

    // The page is drawn, its owner named, so the absence is the end's.
    expect(screen.getByText(/Owner: Ada/)).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "End registration" }),
    ).toBeNull();
  });

  it("says an invitation waits for its owner", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/registered-bots/kit`, () =>
        HttpResponse.json(INVITED),
      ),
      answerPermissionChecks(() => "allow"),
    );
    await renderOne("kit");

    expect(screen.getByText(/Waiting for the owner/)).toBeInTheDocument();
  });

  it("says an ended registration is not there", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/registered-bots/rex`, () =>
        HttpResponse.json({ ...ACTIVE, state: "ended" }),
      ),
      answerPermissionChecks(() => "allow"),
    );
    await renderOne("rex");

    expect(
      screen.getByText("This registration is not there."),
    ).toBeInTheDocument();
  });

  it("says a registration that is not its reader's to see as refused", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/registered-bots/rex`, () =>
        HttpResponse.json({ kind: "permission_denied" }, { status: 403 }),
      ),
      answerPermissionChecks(() => "allow"),
    );
    await renderOne("rex");

    expect(
      screen.getByText("You cannot read this organization's registered bots."),
    ).toBeInTheDocument();
  });
});
