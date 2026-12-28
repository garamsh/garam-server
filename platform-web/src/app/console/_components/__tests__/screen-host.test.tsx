import { act, fireEvent, render, screen } from "@testing-library/react";
import { Suspense, use, useState } from "react";
import { renderToString } from "react-dom/server";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  HeldAccount,
  HeldConsole,
} from "@/app/console/_components/held-account";
import { KeptScreen } from "@/app/console/_components/last-read";
import {
  chatAbout,
  inboxAbout,
} from "@/app/console/_components/last-read-about";
import { loseScreens } from "@/app/console/_components/remembered";
import { Hosted, ScreenHost } from "@/app/console/_components/screen-host";

import ChatLoading from "../../orgs/[org]/chat/loading";
import MailLoading from "../../orgs/[org]/mail/loading";

vi.mock("@/features/auth/actions", () => ({ logOut: vi.fn() }));
vi.mock("@/features/orgs/actions", () => ({
  dropDrafts: vi.fn(),
  dropUnsent: vi.fn(),
}));
vi.mock("next/navigation", () => ({
  useParams: () => ({ org: "acme" }),
  useSearchParams: () => new URLSearchParams(),
}));

/** A screen with a box, holding what is written in it as the chat does. */
function Box({ said }: { said: string }) {
  const [draft, setDraft] = useState("");
  return (
    <>
      <p>{said}</p>
      <textarea
        aria-label="message"
        value={draft}
        onChange={(event) => setDraft(event.target.value)}
      />
    </>
  );
}

/** The page as the server answers it, once it does. */
function Page({
  answer,
  about,
}: {
  answer: Promise<string>;
  about: ReturnType<typeof chatAbout>;
}) {
  const said = use(answer);
  return (
    <KeptScreen whole about={about}>
      <Box said={said} />
    </KeptScreen>
  );
}

describe.each([
  ["chat", ChatLoading, chatAbout("acme", undefined, undefined)],
  ["Inbox", MailLoading, inboxAbout("acme", undefined, undefined)],
])("the %s screen", (_, Loading, about) => {
  beforeEach(() => act(() => loseScreens()));

  function tree(answer: Promise<string> | null) {
    return (
      <>
        <HeldAccount user="kim" />
        <HeldConsole>
          <ScreenHost>
            {answer && (
              <Suspense fallback={<Loading />}>
                <Page answer={answer} about={about} />
              </Suspense>
            )}
          </ScreenHost>
        </HeldConsole>
      </>
    );
  }

  it("keeps the box being written in when the server answers", async () => {
    const first = Promise.resolve("read before");
    const view = render(tree(null));
    await act(async () => view.rerender(tree(first)));
    view.rerender(tree(null));

    let answer: (said: string) => void = () => {};
    const late = new Promise<string>((resolve) => (answer = resolve));
    await act(async () => view.rerender(tree(late)));
    expect(screen.getByText("read before")).toBeInTheDocument();

    const box = screen.getByRole<HTMLTextAreaElement>("textbox");
    box.focus();
    fireEvent.change(box, { target: { value: "half a sentence" } });
    box.setSelectionRange(4, 4);
    await act(async () => answer("read now"));

    expect(screen.getByText("read now")).toBeInTheDocument();
    expect(screen.queryByText("read before")).not.toBeInTheDocument();
    expect(screen.getByRole("textbox")).toBe(box);
    expect(box).toHaveFocus();
    expect(box).toHaveValue("half a sentence");
    expect(box.selectionStart).toBe(4);
  });
});

describe("a screen a document arrives with", () => {
  it("is drawn by the server where it stands", () => {
    const html = renderToString(
      <ScreenHost>
        <Hosted>
          <p>from the server</p>
        </Hosted>
      </ScreenHost>,
    );

    expect(html).toContain("from the server");
  });
});
