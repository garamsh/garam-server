import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { THROUGH_A_BOT, type Choices, type EditorNames } from "../editor/model";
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
  installations: [],
  operators: [],
  clusters: [],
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

function open(outcome: TrialOutcome, replaces = false, initial?: Choices) {
  const ask = vi.fn(async () => outcome);
  const user = userEvent.setup();
  render(
    <TryPolicy
      kind="guardrail"
      text="forbid (principal, action, resource);"
      names={NAMES}
      replaces={replaces}
      initial={initial}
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
    await user.selectOptions(select("Person or bot"), HELPER);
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
    expect(screen.getByText(/A real request is denied/)).toBeInTheDocument();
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

describe("what a trial starts from", () => {
  it("is who, what and where the policy says", async () => {
    const { ask, user } = open(decided, false, {
      who: [{ entity: { type: "Iam::Bot", grn: HELPER } }],
      actions: ["iam:bot.tool-call"],
      where: [{ entity: { type: "Iam::Bot", grn: HELPER } }],
      when: [{ key: "tool", value: "search" }],
    });
    await user.click(button("Try it"));
    await user.click(button("See the answers"));

    expect(ask).toHaveBeenCalledWith({
      subject: { type: "Iam::Bot", grn: HELPER },
      action: "iam:bot.tool-call",
      resource: { type: "Iam::Bot", grn: HELPER },
      context: { tool: "search" },
    });
  });

  it("starts from the action that can be asked of where", async () => {
    const { user } = open(decided, false, {
      who: [{ entity: { type: "Iam::Bot", grn: HELPER } }],
      actions: ["iam:bot.tool-call", "iam:org.read"],
      where: [{ within: { type: "Iam::Org", grn: ORG } }],
      when: [],
    });
    await user.click(button("Try it"));

    expect(select("Action")).toHaveValue("iam:org.read");
    expect(select("Target")).toHaveValue(ORG);
  });

  it("takes the one named over the first that may do it", async () => {
    const { user } = open(decided, false, {
      who: [{ entity: { type: "Iam::Bot", grn: HELPER } }],
      actions: ["iam:org.read"],
      where: [],
      when: [],
    });
    await user.click(button("Try it"));

    expect(select("Person or bot")).toHaveValue(HELPER);
  });

  it("takes a bot where the policy names every bot", async () => {
    const { user } = open(decided, false, {
      who: [
        { kind: "Iam::Bot", within: { type: "Iam::OrgMembers", grn: ORG } },
      ],
      actions: [],
      where: [],
      when: [],
    });
    await user.click(button("Try it"));

    expect(select("Person or bot")).toHaveValue(HELPER);
    expect(screen.queryByText(/cannot be asked of who/)).toBeNull();
  });

  it("says where the policy names one a trial is not asked of", async () => {
    const { user } = open(decided, false, {
      who: [
        {
          entity: {
            type: "Iam::Installation",
            grn: "grn:acme/iam/installation/mailer",
          },
        },
      ],
      actions: [],
      where: [],
      when: [],
    });
    await user.click(button("Try it"));

    expect(screen.getByText(/cannot be asked of who/)).toBeInTheDocument();
  });
});

describe("what a person does only through a bot", () => {
  it("is what the system policy says", () => {
    const policy = readFileSync(
      resolve(
        process.cwd(),
        "../policy/system-policies/user-acts-through-a-bot.cedar",
      ),
      "utf8",
    ).replace(/\/\/.*$/gm, "");
    const named = [...policy.matchAll(/Iam::Action::"([^"]+)"/g)].map(
      ([, name]) => `iam:${name}`,
    );
    expect(named).not.toHaveLength(0);
    expect(named.sort()).toEqual([...THROUGH_A_BOT].sort());
  });

  it("is offered for a bot and not for a person", async () => {
    const { user } = open(decided);
    await user.click(button("Try it"));
    const offered = () =>
      within(select("Action"))
        .getAllByRole<HTMLOptionElement>("option")
        .map((option) => option.value);

    expect(offered()).not.toContain("iam:bot.tool-call");
    await user.selectOptions(select("Person or bot"), HELPER);
    expect(offered()).toContain("iam:bot.tool-call");
  });
});

describe("what a trial is asked of", () => {
  const MAILER = "grn:acme/iam/installation/mailer";

  it("offers an installation, and puts what deletes last", async () => {
    const user = userEvent.setup();
    const host = (name: string) => ({
      name,
      principals: ["Iam::User"],
      resources: ["Iam::Installation"],
    });
    render(
      <TryPolicy
        kind="guardrail"
        text="forbid (principal, action, resource);"
        names={{
          ...NAMES,
          installations: [{ grn: MAILER, name: "Mailer" }],
          catalogue: [host("iam:bot.delete"), host("iam:bot.host")],
        }}
        replaces={false}
        ask={async () => decided}
      />,
    );
    await user.click(button("Try it"));

    expect(select("Target")).toHaveValue(MAILER);
    expect(
      within(select("Action"))
        .getAllByRole<HTMLOptionElement>("option")
        .map((option) => option.value),
    ).toEqual(["iam:bot.host", "iam:bot.delete"]);
  });
});

describe("a bot a user owns", () => {
  it("shows its own answers beside those for its owner", async () => {
    const { user } = open({
      ...decided,
      applied: "allow",
      forOwner: { now: "allow", applied: "deny" },
    });
    await user.click(button("Try it"));
    await user.click(button("See the answers"));

    const side = (name: string) => within(screen.getByRole("region", { name }));
    expect(
      side("The bot on its own").getByRole("group", {
        name: "With this policy on",
      }),
    ).toHaveTextContent("Allowed");
    expect(
      side("The bot for its owner").getByRole("group", {
        name: "With this policy on",
      }),
    ).toHaveTextContent("Denied");
  });
});
