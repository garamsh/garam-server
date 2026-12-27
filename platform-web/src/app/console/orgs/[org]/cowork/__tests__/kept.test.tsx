import { fireEvent, screen, waitFor } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  CoworkKeeper,
  dropPorts,
} from "@/app/console/_components/cowork/ports";
import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { alice, API_URL } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", async () => ({
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  useRouter: () => ({ refresh: () => {}, push: () => {} }),
  usePathname: () => "/console/orgs/acme/cowork/p-plan",
}));

const PAGE = `${API_URL}/v1/orgs/acme/cowork/pages/p-plan`;
const PLAN = coworkPage({
  id: "p-plan",
  title: "Launch plan",
  access: { role: "edit", own: false },
});

async function open(after?: () => void) {
  answerCowork([PLAN]);
  after?.();
  const shown = await renderServerComponent(
    CoworkNodePage({
      params: Promise.resolve({ org: "acme", node: "p-plan" }),
      searchParams: Promise.resolve({}),
    }),
  );
  await screen.findByRole("textbox", { name: "Title" });
  return shown;
}

/** Writes on the page while no write gets through, then leaves it. */
async function writeAndLeave() {
  const tried = vi.fn();
  const shown = await open();
  server.use(
    http.patch(PAGE, () => {
      tried();
      return HttpResponse.error();
    }),
  );
  // jsdom keeps no caret in an editable, so the words are set whole.
  const title = screen.getByRole("textbox", { name: "Title" });
  title.textContent = "Launch plan draft";
  fireEvent.input(title);
  await waitFor(() => expect(tried).toHaveBeenCalled(), { timeout: 4000 });
  shown.unmount();
}

/** Takes what is written from here on, and answers reads with it. */
function takeWrites() {
  const sent: unknown[] = [];
  let kept = PLAN;
  server.use(
    http.get(PAGE, () => HttpResponse.json(kept)),
    http.patch(PAGE, async ({ request }) => {
      const body = (await request.json()) as { title: string };
      sent.push(body.title);
      kept = { ...PLAN, title: body.title, version: 2 };
      return HttpResponse.json(kept);
    }),
  );
  return sent;
}

const asksBeforeGoing = () => {
  const event = new Event("beforeunload", { cancelable: true });
  dispatchEvent(event);
  return event.defaultPrevented;
};

afterEach(() => dropPorts());

describe("writing the server did not keep", () => {
  it("waits off the Cowork, asks before the tab goes and is sent again", async () => {
    await renderServerComponent(
      Promise.resolve(<CoworkKeeper user={alice.grn} />),
    );
    await writeAndLeave();

    expect(asksBeforeGoing()).toBe(true);
    let sent: unknown[] = [];
    await open(() => (sent = takeWrites()));

    await waitFor(() => expect(sent).toContain("Launch plan draft"));
    await waitFor(() =>
      expect(screen.getByRole("textbox", { name: "Title" })).toHaveTextContent(
        "Launch plan draft",
      ),
    );
    await waitFor(() => expect(asksBeforeGoing()).toBe(false));
    // Two writes are waited for.
  }, 20_000);

  it("is not there for another person who signs in", async () => {
    const first = await renderServerComponent(
      Promise.resolve(<CoworkKeeper user={alice.grn} />),
    );
    await writeAndLeave();
    first.unmount();

    await renderServerComponent(Promise.resolve(<CoworkKeeper user="bora" />));
    expect(asksBeforeGoing()).toBe(false);
    let sent: unknown[] = [];
    await open(() => (sent = takeWrites()));

    expect(screen.getByRole("textbox", { name: "Title" })).toHaveTextContent(
      "Launch plan",
    );
    expect(screen.queryByText(/draft/)).not.toBeInTheDocument();
    expect(sent).toEqual([]);
  });
});
