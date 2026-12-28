import { act, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  HeldAccount,
  HeldConsole,
} from "@/app/console/_components/held-account";
import { KeptScreen, LastRead } from "@/app/console/_components/last-read";
import { chatAbout } from "@/app/console/_components/last-read-about";
import { loseScreens } from "@/app/console/_components/remembered";
import { endSession } from "@/app/console/_components/sign-out";

import ChatLoading from "../../orgs/[org]/chat/loading";
import MailLoading from "../../orgs/[org]/mail/loading";
import { inboxAbout } from "../last-read-about";

vi.mock("@/features/auth/actions", () => ({ logOut: vi.fn() }));
vi.mock("@/features/orgs/actions", () => ({
  dropDrafts: vi.fn(),
  dropUnsent: vi.fn(),
}));

let org = "acme";
vi.mock("next/navigation", () => ({
  useParams: () => ({ org }),
  useSearchParams: () => new URLSearchParams(),
}));

type Shown = {
  user?: string;
  at?: string;
  page: "kept" | "loading" | "failed" | "refused";
  words?: string;
};

function tree({ user = "ana", at = "acme", page, words }: Shown) {
  const about = chatAbout(at, undefined, undefined);
  return (
    <>
      <HeldAccount user={user} />
      <HeldConsole>
        {page === "loading" ? (
          <LastRead about={about} otherwise={<p>nothing held</p>} />
        ) : (
          <KeptScreen
            key={page}
            about={about}
            failed={page !== "kept"}
            failure={page === "failed" && <p>not read</p>}
          >
            <p>{words}</p>
          </KeptScreen>
        )}
      </HeldConsole>
    </>
  );
}

/** A screen read once by `user`, then left. */
function readAndLeave(user: string, words = "two unread") {
  const view = render(tree({ user, page: "kept", words }));
  view.rerender(tree({ user, page: "loading" }));
  return view;
}

describe("what a chat or Inbox screen last read", () => {
  beforeEach(() => {
    org = "acme";
    act(() => loseScreens());
  });

  it("is drawn while the screen is read again", () => {
    readAndLeave("u1");

    expect(screen.getByText("two unread")).toBeInTheDocument();
  });

  it("gives way to what is read anew", () => {
    const view = readAndLeave("u2");
    view.rerender(tree({ user: "u2", page: "kept", words: "your turn" }));
    expect(screen.queryByText("two unread")).not.toBeInTheDocument();
    view.rerender(tree({ user: "u2", page: "loading" }));

    expect(screen.getByText("your turn")).toBeInTheDocument();
  });

  it("is not drawn for another organization", () => {
    const view = readAndLeave("u3");
    view.rerender(tree({ user: "u3", at: "globex", page: "loading" }));

    expect(screen.getByText("nothing held")).toBeInTheDocument();
  });

  it("is not drawn for another account", () => {
    const view = readAndLeave("u4");
    view.rerender(tree({ user: "u5", page: "loading" }));

    expect(screen.getByText("nothing held")).toBeInTheDocument();
  });

  it("is not drawn after sign-out", async () => {
    const view = readAndLeave("u6");
    await act(async () => endSession());
    view.rerender(tree({ user: "u6", page: "loading" }));

    expect(screen.getByText("nothing held")).toBeInTheDocument();
  });

  it("is not drawn after a loss of access", () => {
    readAndLeave("u7");
    act(() => loseScreens());

    expect(screen.getByText("nothing held")).toBeInTheDocument();
  });

  it("stays under the failure where the new read fails", () => {
    const view = readAndLeave("u8");
    view.rerender(
      tree({ user: "u8", page: "failed", words: "could not be read" }),
    );
    expect(screen.getByText("not read")).toBeInTheDocument();
    expect(screen.getByText("two unread")).toBeInTheDocument();

    // And what failed was not held in its place.
    view.rerender(tree({ user: "u8", page: "loading" }));
    expect(screen.getByText("two unread")).toBeInTheDocument();
  });

  it("is not shown under a refusal", () => {
    const view = readAndLeave("u9");
    view.rerender(tree({ user: "u9", page: "refused", words: "not yours" }));

    expect(screen.getByText("not yours")).toBeInTheDocument();
    expect(screen.queryByText("two unread")).not.toBeInTheDocument();
  });
});

describe.each([
  ["chat", ChatLoading, chatAbout("acme", undefined, undefined)],
  ["Inbox", MailLoading, inboxAbout("acme", undefined, undefined)],
])("the %s loading shape", (_, Loading, about) => {
  function at(shown: "kept" | "loading") {
    return (
      <>
        <HeldAccount user="lee" />
        <HeldConsole>
          {shown === "kept" ? (
            <KeptScreen about={about}>
              <p>read before</p>
            </KeptScreen>
          ) : (
            <Loading />
          )}
        </HeldConsole>
      </>
    );
  }

  beforeEach(() => {
    org = "acme";
    act(() => loseScreens());
  });

  it("is what was read last", () => {
    const view = render(at("kept"));
    view.rerender(at("loading"));

    expect(screen.getByText("read before")).toBeInTheDocument();
  });

  it("holds nothing of another organization", () => {
    const view = render(at("kept"));
    org = "globex";
    view.rerender(at("loading"));

    expect(screen.queryByText("read before")).not.toBeInTheDocument();
  });
});
