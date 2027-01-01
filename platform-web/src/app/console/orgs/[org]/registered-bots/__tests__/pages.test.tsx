import { screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import RegisteredBotPage from "@/app/console/orgs/[org]/registered-bots/[bot]/page";
import RegisteredBotsPage from "@/app/console/orgs/[org]/registered-bots/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

import { ACTIVE, REQUESTED } from "./fixtures";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  usePathname: () => "/console/orgs/acme/registered-bots",
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
}));

function answer(bots: unknown[]) {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/bot-registrations`, () =>
      HttpResponse.json({ bots }),
    ),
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
  it("splits active bots from the applications waiting for acceptance", async () => {
    answer([ACTIVE, REQUESTED]);
    await renderList();

    expect(
      screen.getByRole("region", { name: /Registered/ }),
    ).toHaveTextContent("Rex");
    expect(
      screen.getByRole("region", { name: /Waiting for acceptance/ }),
    ).toHaveTextContent("Ivy");
  });

  it("offers the organization no way to invite or ask for a bot (garam ADR-0335)", async () => {
    answer([ACTIVE]);
    await renderList();

    expect(screen.queryByRole("button", { name: /Invite|Ask/ })).toBeNull();
    expect(screen.queryByRole("link", { name: /requested/i })).toBeNull();
  });

  it("says a refusal, never an empty list", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bot-registrations`, () =>
        HttpResponse.json({ kind: "permission_denied" }, { status: 403 }),
      ),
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
  it("shows the SOUL, the owner's PC and the decisions to an administrator", async () => {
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
      screen.getByText(/the owner and their personal bot can open it/),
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

  it("draws the bot's mail while the registration is active", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/registered-bots/rex`, () =>
        HttpResponse.json(ACTIVE),
      ),
      http.get(`${API_URL}/v1/orgs/acme/registered-bots/ivy`, () =>
        HttpResponse.json(REQUESTED),
      ),
      http.get(`${API_URL}/v1/orgs/acme/bots/:bot/email`, () =>
        HttpResponse.json({ on: true }),
      ),
    );
    await renderOne("rex");
    expect(screen.getByRole("region", { name: "Mail" })).toBeVisible();
    document.body.replaceChildren();

    await renderOne("ivy");
    expect(screen.queryByRole("region", { name: "Mail" })).toBeNull();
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
