import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import BotRequestsPage from "@/app/console/orgs/[org]/registered-bots/requests/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  usePathname: () => "/console/orgs/acme/registered-bots/requests",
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

const person = { grn: "grn:root/iam/user/ada", name: "Ada" };
const admin = { grn: "grn:root/iam/user/root", name: "Root" };

const ASKED = {
  id: "11111111-1111-4111-8111-111111111111",
  org: "acme",
  name: "Release helper",
  soul: "You keep the release notes.",
  state: "asked",
  ownedBy: "organization",
  person,
  requestedBy: admin,
  createdAt: "2026-12-13T00:00:00Z",
  expiresAt: "2027-01-12T00:00:00Z",
};

const ACCEPTED = {
  ...ASKED,
  id: "22222222-2222-4222-8222-222222222222",
  name: "Triage helper",
  state: "accepted",
  bot: "grn:acme/iam/agent/0123456789abcdef",
  decidedAt: "2026-12-13T01:00:00Z",
};

function answer(requests: unknown[], may: "allow" | "deny" = "allow") {
  server.use(
    http.get(`${API_URL}/orgs/acme/bot-creation-requests`, () =>
      HttpResponse.json({ requests }),
    ),
    http.get(`${API_URL}/orgs/acme/members`, () => HttpResponse.json(MEMBERS)),
    answerPermissionChecks(() => may),
  );
}

const render = () =>
  renderServerComponent(
    BotRequestsPage({ params: Promise.resolve({ org: "acme" }) }),
    { wrapper: TooltipProvider },
  );

describe("the bot requests page", () => {
  it("lists what was asked, split by whether it was answered, as the organization's own", async () => {
    answer([ASKED, ACCEPTED]);
    await render();

    expect(screen.getByText("Release helper")).toBeInTheDocument();
    expect(screen.getByText("Triage helper")).toBeInTheDocument();
    expect(screen.getByText("Created as 0123456789abcdef")).toBeInTheDocument();
    expect(screen.getAllByText("This organization")).toHaveLength(2);
    expect(
      screen.getByRole("button", { name: "Ask a member to create a bot" }),
    ).toBeEnabled();
    expect(screen.getAllByRole("button", { name: "Withdraw" })).toHaveLength(1);
  });

  it("shows the SOUL that was asked for", async () => {
    answer([ASKED]);
    await render();
    await userEvent.setup().click(screen.getByText("Show the SOUL"));

    expect(screen.getByText("You keep the release notes.")).toBeVisible();
  });

  it("offers no request or withdrawal where the server denies iam:bot.request", async () => {
    answer([ASKED], "deny");
    await render();

    expect(
      screen.queryByRole("button", { name: "Ask a member to create a bot" }),
    ).toBeNull();
    expect(screen.queryByRole("button", { name: "Withdraw" })).toBeNull();
  });

  it("says a list garam refused, and does not show it as empty", async () => {
    server.use(
      http.get(`${API_URL}/orgs/acme/bot-creation-requests`, () =>
        HttpResponse.json(
          { kind: "permission_denied", message: "no" },
          { status: 403 },
        ),
      ),
      http.get(`${API_URL}/orgs/acme/members`, () =>
        HttpResponse.json(MEMBERS),
      ),
      answerPermissionChecks(() => "deny"),
    );
    await render();

    expect(
      screen.getByText(
        "You cannot read the bots this organization asked members to create.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.queryByText("No request is waiting for an answer."),
    ).toBeNull();
  });

  it("is worded in Korean", async () => {
    language.value = "ko";
    answer([ASKED]);
    await render();
    language.value = "en";

    expect(screen.getByText("구성원에게 요청한 봇")).toBeInTheDocument();
    expect(screen.getByText("대기 중")).toBeInTheDocument();
  });
});
