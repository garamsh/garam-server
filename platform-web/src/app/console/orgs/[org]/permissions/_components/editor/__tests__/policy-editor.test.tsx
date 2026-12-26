import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { CheckOutcome, Choices, EditorNames, PolicyDraft } from "../model";
import { PolicyEditor } from "../policy-editor";

vi.mock(
  "@/app/console/orgs/[org]/permissions/_components/editor/code-mirror",
  () => import("@/testing/mocks/code-mirror"),
);

const ORG = "grn:acme/iam/org/acme";
const ALICE = "grn:acme/iam/user/alice";

const NAMES: EditorNames = {
  org: { grn: ORG, name: "Acme" },
  members: [{ grn: ALICE, name: "Alice" }],
  teams: [],
  bots: [],
  projects: [],
  installations: [],
  operators: [],
  clusters: [],
  actions: ["iam:document.read", "iam:bot.tool-call"],
  catalogue: [],
};

const alice = { entity: { type: "Iam::User", grn: ALICE } };
const wholeOrg = { within: { type: "Iam::Org", grn: ORG } };

const ONE_PERSON: Choices = {
  who: [alice],
  actions: ["iam:document.read"],
  where: [wholeOrg],
  when: [],
};

type Check = (kind: string, draft: PolicyDraft) => Promise<CheckOutcome>;

const read =
  (choices?: Choices): Check =>
  async (_kind, draft) => ({
    status: "ok",
    problems: [],
    choices: "choices" in draft ? draft.choices : choices,
    text: "choices" in draft ? "permit (written);" : undefined,
  });

/** A check that answers typed text as it is, and writes picked choices. */
const service = (choices: Choices) => vi.fn<Check>(read(choices));

function renderEditor(check: Check, initialText = "permit (read);") {
  return render(
    <PolicyEditor
      kind="permit"
      initialText={initialText}
      names={NAMES}
      check={check}
      header={({ savable, sentence }) => (
        <>
          <p data-testid="sentence">{sentence}</p>
          <button type="submit" disabled={!savable}>
            Save
          </button>
        </>
      )}
    />,
  );
}

const save = () => screen.getByRole("button", { name: "Save" });
const row = (name: string) => screen.getByRole("group", { name });

describe("the policy editor's choices", () => {
  it("hands the choices shown to what is drawn above it", async () => {
    render(
      <PolicyEditor
        kind="permit"
        initialText="permit (read);"
        names={NAMES}
        check={service(ONE_PERSON)}
        header={({ choices }) => (
          <p data-testid="actions">{choices?.actions.join()}</p>
        )}
      />,
    );

    await waitFor(() =>
      expect(screen.getByTestId("actions")).toHaveTextContent(
        "iam:document.read",
      ),
    );
  });

  it("never turns a list the person emptied into everyone", async () => {
    const user = userEvent.setup();
    const check = service(ONE_PERSON);
    renderEditor(check);
    await screen.findByRole("button", { name: "Remove Alice" });
    check.mockClear();

    await user.click(screen.getByRole("button", { name: "Remove Alice" }));

    expect(within(row("Who")).getByText("Pick at least one")).toBeVisible();
    expect(within(row("Who")).queryByText("anyone")).not.toBeInTheDocument();
    expect(save()).toBeDisabled();
    await new Promise((done) => setTimeout(done, 600));
    expect(check).not.toHaveBeenCalled();

    // The control: an item back in the list is checked and may be saved.
    await user.click(screen.getByRole("button", { name: "Add to Who" }));
    await user.click(screen.getByRole("option", { name: "Alice" }));
    await waitFor(() => expect(save()).toBeEnabled());
    expect(check).toHaveBeenCalledTimes(1);
  });

  it("searches what is picked from and stays open while picking", async () => {
    const user = userEvent.setup();
    renderEditor(service(ONE_PERSON));
    await screen.findByRole("button", { name: "Remove Alice" });
    await user.click(screen.getByRole("button", { name: "Add to Can do" }));
    const offered = () =>
      screen.getAllByRole("option").map((option) => option.textContent);

    // Documents lead, and what is chosen is said to be.
    expect(offered()).toEqual(["Read documentschosen", "Call tools"]);
    await user.type(screen.getByRole("combobox", { name: "Search" }), "tool");
    expect(offered()).toEqual(["Call tools"]);
    await user.click(screen.getByRole("option", { name: "Call tools" }));

    expect(
      await screen.findByRole("button", { name: "Remove Call tools" }),
    ).toBeInTheDocument();
    // Picked again, it is taken away, and the list is still there.
    await user.click(screen.getByRole("option", { name: /Call tools/ }));
    expect(
      screen.queryByRole("button", { name: "Remove Call tools" }),
    ).not.toBeInTheDocument();
  });

  it("names a connector, and shortens what no list names", async () => {
    const connector = "grn:acme/iam/installation/mailer";
    const unknown = "grn:acme/iam/document/01JABCDEFGHJKMNPQRSTVWXYZ0";
    render(
      <PolicyEditor
        kind="permit"
        initialText="permit (read);"
        names={{
          ...NAMES,
          installations: [{ grn: connector, name: "Mailer" }],
        }}
        check={service({
          who: [{ entity: { type: "Iam::Installation", grn: connector } }],
          actions: [],
          where: [{ entity: { type: "Iam::Document", grn: unknown } }],
          when: [],
        })}
      />,
    );

    expect(
      await screen.findByRole("button", { name: "Remove Mailer" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", {
        name: "Remove 01JABCDEFGHJKMNPQRSTVWX…",
      }),
    ).toBeInTheDocument();
  });

  it("says anyone only of a list open in the text", async () => {
    renderEditor(
      service({ who: [], actions: [], where: [], when: [] } as Choices),
    );

    expect(
      await within(
        await screen.findByRole("group", { name: "Who" }),
      ).findByText("anyone"),
    ).toBeVisible();
    expect(within(row("Can do")).getByText("everything")).toBeVisible();
    expect(within(row("Where")).getByText("everywhere")).toBeVisible();
    expect(within(row("When")).getByText("Always")).toBeVisible();
  });

  it("holds a save until picked choices are written into the text", async () => {
    const user = userEvent.setup();
    let answer: (outcome: CheckOutcome) => void = () => {};
    const check = vi.fn<Check>(read(ONE_PERSON));
    renderEditor(check);
    await screen.findByRole("group", { name: "Who" });
    check.mockImplementation(() => new Promise((done) => (answer = done)));

    await user.click(screen.getByRole("button", { name: "Add to Can do" }));
    await user.click(screen.getByRole("option", { name: /tool/i }));

    expect(save()).toBeDisabled();
    await waitFor(() => expect(check).toHaveBeenCalledTimes(2));
    expect(save()).toBeDisabled();
    act(() =>
      answer({ status: "ok", problems: [], text: "permit (two actions);" }),
    );
    await waitFor(() => expect(save()).toBeEnabled());
    expect(screen.getByLabelText("Cedar text")).toHaveValue(
      "permit (two actions);",
    );
  });

  it("shows no choices of an earlier text", async () => {
    const user = userEvent.setup();
    renderEditor(service(ONE_PERSON));
    await screen.findByRole("button", { name: "Remove Alice" });

    await user.type(screen.getByLabelText("Cedar text"), " ");

    // Editing a chip of the earlier text would write over what was typed.
    expect(
      screen.queryByRole("button", { name: "Remove Alice" }),
    ).not.toBeInTheDocument();
    expect(
      await screen.findByRole("button", { name: "Remove Alice" }),
    ).toBeVisible();
  });

  it("takes only the answer to the latest text", async () => {
    const user = userEvent.setup();
    const answers: ((outcome: CheckOutcome) => void)[] = [];
    const check = vi.fn<Check>(
      () => new Promise((done) => void answers.push(done)),
    );
    renderEditor(check);
    await waitFor(() => expect(answers).toHaveLength(1));

    await user.type(screen.getByLabelText("Cedar text"), "x");
    await waitFor(() => expect(answers).toHaveLength(2));
    act(() => answers[1]({ status: "ok", problems: [] }));
    act(() =>
      answers[0]({
        status: "ok",
        problems: [{ message: "stale", line: 1, column: 1 }],
      }),
    );

    expect(await screen.findByText("No problems")).toBeVisible();
    expect(screen.queryByText(/stale/)).not.toBeInTheDocument();
  });

  it("keeps the marks past the check's bound and asks again", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const check = vi.fn<Check>(async () => ({
      status: "ok",
      problems: [{ message: "no such thing", line: 1, column: 3 }],
    }));
    renderEditor(check);
    await screen.findByText("Line 1, column 3: no such thing");
    check.mockImplementation(async () => ({ status: "busy" }));

    await user.type(screen.getByLabelText("Cedar text"), " ");
    await act(() => vi.advanceTimersByTimeAsync(500));

    expect(screen.getByText("Could not check yet")).toBeVisible();
    expect(screen.getByText("Line 1, column 3: no such thing")).toBeVisible();
    // The save decides; a check that was not made holds nothing.
    expect(save()).toBeEnabled();

    check.mockImplementation(read());
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(screen.getByText("No problems")).toBeVisible();
    vi.useRealTimers();
  });

  it("says that every condition must hold", async () => {
    renderEditor(
      service({
        ...ONE_PERSON,
        actions: ["iam:bot.tool-call"],
        when: [
          { key: "tool", value: "a" },
          { key: "tool", value: "b" },
        ],
      }),
    );

    const when = await screen.findByRole("group", { name: /^When/ });
    expect(screen.getByText("All must match")).toBeVisible();
    expect(within(when).getByText("and Tool = b")).toBeVisible();
    expect(screen.getByTestId("sentence")).toHaveTextContent(
      "Only when Tool = a and Tool = b.",
    );
  });
});
