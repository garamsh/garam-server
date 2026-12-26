import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { EditorNames } from "../editor/model";
import { TryPolicy, type TrialOutcome } from "../try-policy";

const ORG = "grn:acme/iam/org/acme";
const ALICE = "grn:root/iam/user/alice";
const HELPER = "grn:acme/iam/bot/helper";

const NAMES: EditorNames = {
  org: { grn: ORG, name: "Acme" },
  members: [{ grn: ALICE, name: "Alice" }],
  teams: [],
  bots: [{ grn: HELPER, name: "Helper" }],
  projects: [],
  actions: [],
  catalogue: [
    {
      name: "iam:org.read",
      principals: ["Iam::User", "Iam::Bot"],
      resources: ["Iam::Org"],
    },
    {
      name: "iam:bot.tool-call",
      principals: ["Iam::User", "Iam::Bot"],
      resources: ["Iam::Bot"],
    },
    {
      name: "iam:chat.post",
      principals: ["Iam::User"],
      resources: ["Iam::Org"],
    },
  ],
};

const decided: TrialOutcome = {
  status: "ok",
  problems: [],
  needs: [],
  now: "allow",
  applied: "deny",
};

function open(outcome: TrialOutcome, replaces = false) {
  const ask = vi.fn(async () => outcome);
  const user = userEvent.setup();
  render(
    <TryPolicy
      kind="guardrail"
      text="forbid (principal, action, resource);"
      names={NAMES}
      replaces={replaces}
      ask={ask}
    />,
  );
  return { ask, user };
}

const button = (name: string) => screen.getByRole("button", { name });
const select = (name: string) => screen.getByRole("combobox", { name });
const answer = (name: string) => screen.getByRole("group", { name });

describe("trying a policy", () => {
  it("shows today's answer beside the one with the policy on", async () => {
    const { ask, user } = open(decided);
    await user.click(button("Try it"));
    await user.click(button("See the answers"));

    expect(ask).toHaveBeenCalledWith({
      subject: { type: "Iam::User", grn: ALICE },
      action: "iam:org.read",
      resource: { type: "Iam::Org", grn: ORG },
    });
    expect(answer("Now")).toHaveTextContent("Allowed");
    expect(answer("With this policy on")).toHaveTextContent("Denied");
  });

  it("names the second answer for a stored policy's next version", async () => {
    const { user } = open(decided, true);
    await user.click(button("Try it"));
    await user.click(button("See the answers"));

    expect(answer("With this version as default")).toHaveTextContent("Denied");
  });

  it("offers only what the one asked about may do, and to what", async () => {
    const { user } = open(decided);
    await user.click(button("Try it"));
    await user.selectOptions(select("Person or bot"), HELPER);

    expect(
      within(select("Action")).queryByRole("option", { name: "Post messages" }),
    ).not.toBeInTheDocument();
    await user.selectOptions(select("Action"), "iam:bot.tool-call");
    expect(within(select("Target")).getAllByRole("option")).toHaveLength(1);
    expect(select("Target")).toHaveValue(HELPER);
  });

  it("asks for the value an action needs and drops a stale answer", async () => {
    const { ask, user } = open({ ...decided, needs: ["tool"], now: undefined });
    await user.click(button("Try it"));
    await user.selectOptions(select("Action"), "iam:bot.tool-call");
    await user.click(button("See the answers"));

    expect(
      screen.getByText("Enter a value for Tool to get an answer."),
    ).toBeInTheDocument();
    expect(screen.queryByText("Denied")).not.toBeInTheDocument();

    await user.type(screen.getByRole("textbox", { name: "Tool" }), "search");
    expect(screen.queryByText(/Enter a value/)).not.toBeInTheDocument();
    await user.click(button("See the answers"));
    expect(ask).toHaveBeenLastCalledWith(
      expect.objectContaining({ context: { tool: "search" } }),
    );
  });

  it("does not call what it could not judge a denial", async () => {
    const { user } = open({ ...decided, applied: "unknown" });
    await user.click(button("Try it"));
    await user.click(button("See the answers"));

    expect(answer("With this policy on")).toHaveTextContent("Cannot tell");
    expect(screen.getByText(/does not mean denied/)).toBeInTheDocument();
    expect(screen.queryByText("Denied")).not.toBeInTheDocument();
  });

  it("says where the code is at fault and shows no answer", async () => {
    const { user } = open({
      status: "ok",
      problems: [{ message: "unexpected token", line: 2, column: 5 }],
      needs: [],
    });
    await user.click(button("Try it"));
    await user.click(button("See the answers"));

    expect(screen.getByText(/unexpected token/)).toBeInTheDocument();
    expect(screen.queryByRole("group", { name: "Now" })).toBeNull();
  });

  it.each([
    ["nothing", "This cannot be tried."],
    ["busy", "Too many tries. Try again shortly."],
    ["failed", "Could not ask. Try again."],
  ] as const)("says when the answer is %s", async (status, said) => {
    const { user } = open({ status });
    await user.click(button("Try it"));
    await user.click(button("See the answers"));

    expect(screen.getByText(said)).toBeInTheDocument();
  });
});
