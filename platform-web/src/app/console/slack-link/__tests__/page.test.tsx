import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import SlackLinkPage from "@/app/console/slack-link/page";
import { startSlackLink } from "@/features/orgs/actions";
import { API_URL, alice } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";
import type { components } from "@garam/platform-sdk-ts/api";

vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
}));

const LINK = `${API_URL}/v1/orgs/acme/slack/link`;
const SIGN_IN = "https://slack.com/openid/connect/authorize?state=s";

function garamSays(link: components["schemas"]["SlackLink"]) {
  server.use(http.get(LINK, () => HttpResponse.json(link)));
}

function open(query: Record<string, string> = { org: "acme" }) {
  return renderServerComponent(
    SlackLinkPage({ searchParams: Promise.resolve(query) }),
  );
}

/** What the page's form sends for the account it was drawn for. */
function formOf(shown: string): FormData {
  const form = new FormData();
  form.set("org", "acme");
  form.set("shown", shown);
  return form;
}

beforeEach(() => {
  garamSays({ connected: true });
});

describe("the page that links a Slack account", () => {
  it("says whom an account is linked to and starts nothing by itself", async () => {
    const started = vi.fn();
    server.use(http.post(LINK, started));
    await open({ org: "acme", account: alice.grn });

    expect(
      screen.getByText(/call Acme's bots from Slack as Alice/),
    ).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Sign in to Slack" }),
    ).toBeVisible();
    expect(started).not.toHaveBeenCalled();
  });

  it("sends the person the page was drawn for to Slack's sign-in", async () => {
    server.use(
      http.post(LINK, () => HttpResponse.json({ authorizationUrl: SIGN_IN })),
    );

    await expect(
      startSlackLink({ status: "idle" }, formOf(alice.grn)),
    ).rejects.toThrow(`NEXT_REDIRECT:${SIGN_IN}`);
  });

  it("links nobody where the browser is another member's than the app", async () => {
    await open({ org: "acme", account: "grn:root/iam/user/bob" });

    expect(
      screen.getByText(
        "This browser is signed in to a different account than the app.",
      ),
    ).toBeVisible();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    const next = new URLSearchParams(
      screen
        .getByRole("link", { name: "Sign in with another account" })
        .getAttribute("href")!
        .split("?")[1],
    ).get("next");
    expect(next).toBe(
      "/console/slack-link?org=acme&account=grn%3Aroot%2Fiam%2Fuser%2Fbob",
    );
  });

  it("starts nothing where the browser signed in as another since", async () => {
    const started = vi.fn();
    server.use(
      http.post(LINK, () => {
        started();
        return HttpResponse.json({ authorizationUrl: SIGN_IN });
      }),
    );

    expect(
      await startSlackLink({ status: "idle" }, formOf("grn:root/iam/user/bob")),
    ).toEqual({ status: "changed" });
    expect(started).not.toHaveBeenCalled();
  });

  it("says that an account is linked as garam does, whatever the address says", async () => {
    garamSays({
      connected: true,
      linked: { name: "ada.l", at: "2027-01-01T00:00:00Z" },
    });
    await open({ org: "acme", result: "slack_denied" });

    expect(
      screen.getByText("Your Slack account ada.l is linked."),
    ).toBeVisible();
    expect(screen.getByText("You can go back to the app.")).toBeVisible();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("does not take the address's word that an account is linked", async () => {
    await open({ org: "acme", result: "linked" });

    expect(screen.queryByText(/^Your Slack account/)).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Sign in to Slack" }),
    ).toBeVisible();
  });

  it.each([
    [
      "slack_other_workspace",
      "You signed in to a Slack workspace that Acme did not connect. Sign in to Acme's workspace.",
    ],
    ["slack_denied", "Slack did not allow it, so your account was not linked."],
    [
      "slack_account_taken",
      "Another member has already linked this Slack account.",
    ],
    [
      "slack_link_expired",
      "It was not finished in this browser within ten minutes.",
    ],
    ["slack_no_answer", "Slack did not answer. Try again in a moment."],
  ])("says why a try ended with %s", async (result, why) => {
    await open({ org: "acme", result });

    expect(screen.getByRole("alert")).toHaveTextContent(why);
    expect(
      screen.getByRole("button", { name: "Sign in to Slack again" }),
    ).toBeVisible();
  });

  it("says that an account was not linked for a reason it does not know", async () => {
    await open({ org: "acme", result: "slack_something_new" });

    expect(screen.getByRole("alert")).toHaveTextContent(
      /^Your Slack account was not linked\.$/,
    );
  });

  it("sends who came back with a try that is nobody's to the app", async () => {
    await open({ result: "slack_link_expired" });

    expect(screen.getByRole("alert")).toHaveTextContent(
      "Start again from the app.",
    );
  });

  it("offers nothing where the organization connected no workspace", async () => {
    garamSays({ connected: false });
    await open();

    expect(screen.getByText("Acme has not connected Slack.")).toBeVisible();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("says so where garam refuses the start", async () => {
    server.use(
      http.post(LINK, () =>
        problem(409, "failed_precondition", "linked already", {
          reason: "slack_linked",
        }),
      ),
    );
    await open();
    await userEvent.click(
      screen.getByRole("button", { name: "Sign in to Slack" }),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Your Slack account was not linked.",
    );
  });
});
