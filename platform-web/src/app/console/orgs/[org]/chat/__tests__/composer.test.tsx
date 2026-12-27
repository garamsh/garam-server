import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Composer } from "@/app/console/orgs/[org]/chat/_components/composer";
import {
  ReplyKeeper,
  useReplying,
} from "@/app/console/orgs/[org]/chat/_components/reply";

const actions = vi.hoisted(() => {
  const kept = new Map<string, string>();
  return {
    postChatMessage: vi.fn(),
    kept,
    replyStore: {
      readReply: async (key: string) => kept.get(key) ?? "",
      keepReply: async (key: string, text: string) => void kept.set(key, text),
      dropReply: async (key: string) => void kept.delete(key),
    },
  };
});
vi.mock("next/navigation", async (original) => ({
  ...(await original<object>()),
  useRouter: () => ({ refresh: () => {} }),
}));
vi.mock("@/features/orgs/actions", () => actions);

beforeEach(() => {
  actions.kept.clear();
  actions.postChatMessage.mockReset();
  actions.postChatMessage.mockResolvedValue({ status: "done" });
});

function draw(to = "grn:x") {
  render(<Composer org="acme" me="grn:me" to={to} placeholder="Message Loa" />);
  return screen.getByRole("textbox", { name: "Message Loa" });
}

describe("the composer", () => {
  it("sends on Enter, breaks the line on Shift+Enter and empties once kept", async () => {
    const box = draw();
    await userEvent.type(box, "one{Shift>}{Enter}{/Shift}two{Enter}");

    await waitFor(() => expect(box).toHaveValue(""));
    expect(actions.postChatMessage).toHaveBeenCalledTimes(1);
    const sent = actions.postChatMessage.mock.calls[0][1] as FormData;
    // A form's own line break is CRLF.
    expect(String(sent.get("body")).replace("\r\n", "\n")).toBe("one\ntwo");
  });

  it("sends nothing on the Enter that ends a Korean composition", async () => {
    const box = draw();
    await userEvent.type(box, "안녕");

    fireEvent.keyDown(box, { key: "Enter", isComposing: true });
    fireEvent.keyDown(box, { key: "Enter", keyCode: 229 });

    expect(actions.postChatMessage).not.toHaveBeenCalled();
    expect(box).toHaveValue("안녕");
  });

  it("says a refusal and keeps what was written", async () => {
    actions.postChatMessage.mockResolvedValue({
      status: "error",
      message: "Couldn't send.",
    });
    const box = draw();
    await userEvent.type(box, "keep me{Enter}");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Couldn't send.",
    );
    expect(box).toHaveValue("keep me");
  });

  it("keeps what is written for its own chat, until it is sent", async () => {
    const first = draw();
    await userEvent.type(first, "half");
    cleanup();

    expect(draw("grn:other")).toHaveValue("");
    cleanup();

    const back = draw();
    await waitFor(() => expect(back).toHaveValue("half"));
    await userEvent.type(back, "{Enter}");
    await waitFor(() => expect(actions.kept.size).toBe(0));
  });

  it("sends what it quotes with the message, then quotes nothing", async () => {
    function Choose() {
      const { quote } = useReplying();
      return (
        <button
          type="button"
          onClick={() => quote({ id: "7", author: "Loa", text: "done" })}
        >
          Choose
        </button>
      );
    }
    render(
      <ReplyKeeper>
        <Choose />
        <Composer org="acme" me="grn:me" to="grn:x" placeholder="Message Loa" />
      </ReplyKeeper>,
    );
    await userEvent.click(screen.getByRole("button", { name: "Choose" }));
    await userEvent.type(screen.getByRole("textbox"), "why?{Enter}");

    await waitFor(() =>
      expect(screen.queryByText("done")).not.toBeInTheDocument(),
    );
    const sent = actions.postChatMessage.mock.calls[0][1] as FormData;
    expect(sent.get("repliedTo")).toBe("7");
  });

  it("offers no sending of nothing", async () => {
    const box = draw();
    await userEvent.type(box, "   {Enter}");

    expect(screen.getByRole("button", { name: "Send" })).toHaveAttribute(
      "aria-disabled",
      "true",
    );
    expect(actions.postChatMessage).not.toHaveBeenCalled();
  });
});

describe("a suggestion in the composer", () => {
  it("is taken with Tab, sends nothing and is kept as what was written", async () => {
    render(
      <Composer
        org="acme"
        me="grn:me"
        to="grn:x"
        placeholder="Message Loa"
        suggestion={{ of: "7", text: "and the logs?" }}
      />,
    );
    const box = screen.getByRole("textbox", { name: "Message Loa" });
    expect(box).toHaveAttribute("placeholder", "and the logs?");

    box.focus();
    await userEvent.tab();

    expect(box).toHaveValue("and the logs?");
    expect(box).toHaveFocus();
    expect(actions.postChatMessage).not.toHaveBeenCalled();
    expect([...actions.kept.values()]).toEqual(["and the logs?"]);
  });
});
