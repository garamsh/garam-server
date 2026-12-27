import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { KeptWriting } from "@garam/design/cowork/port/port.ts";

import { OrgCoworkHome } from "@/app/console/_components/cowork/cowork-home";
import {
  CoworkKeeper,
  dropPorts,
  portFor,
} from "@/app/console/_components/cowork/ports";
import { ReportShellCowork } from "@/app/console/_components/cowork/report";
import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

// The browser's store is replaced by one in memory: what it keeps is
// cowork-drafts.test.ts's.
const drafts = vi.hoisted(() => {
  const records: KeptWriting[] = [];
  const store = {
    keep: vi.fn(async () => "kept" as const),
    drop: vi.fn(async () => {}),
    take: vi.fn(async () => records.splice(0)),
    pages: vi.fn(async () => [{ page: "p-plan", at: 0 }]),
    discard: vi.fn(async () => {}),
    access: vi.fn(async () => {}),
  };
  return {
    records,
    store,
    createDraftStore: vi.fn(() => store),
    sweepDrafts: vi.fn(async () => {}),
  };
});
vi.mock("@/features/orgs/actions", async (original) => ({
  ...(await original<object>()),
  createDraftStore: drafts.createDraftStore,
  sweepDrafts: drafts.sweepDrafts,
}));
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

async function open(page = PLAN) {
  answerCowork([page]);
  await renderServerComponent(
    CoworkNodePage({
      params: Promise.resolve({ org: "acme", node: "p-plan" }),
      searchParams: Promise.resolve({}),
    }),
  );
  await screen.findByRole("textbox", { name: "Title" });
}

afterEach(() => {
  dropPorts();
  vi.clearAllMocks();
  drafts.records.length = 0;
});

describe("unsaved writing kept by the browser", () => {
  it("is one person's store on each port, and none for nobody", () => {
    void portFor("alice", "acme").drafts?.pages();
    expect(drafts.store.pages).toHaveBeenCalled();
    expect(drafts.createDraftStore).toHaveBeenCalledWith("alice", "acme");
    expect(portFor("", "acme").drafts).toBeUndefined();
  });

  it("is swept for the person as the console loads", async () => {
    await renderServerComponent(Promise.resolve(<CoworkKeeper user="alice" />));

    expect(drafts.sweepDrafts).toHaveBeenCalledWith("alice");
  });

  it("is said to be kept on the page that cannot be written", async () => {
    await open();
    server.use(http.patch(PAGE, () => HttpResponse.error()));
    // jsdom keeps no caret in an editable, so the words are set whole.
    const title = screen.getByRole("textbox", { name: "Title" });
    title.textContent = "Launch plan draft";
    fireEvent.input(title);

    // A part of the save line, which also says why it is not saved.
    expect(
      await screen.findByText(/Kept on this computer/, {}, { timeout: 4000 }),
    ).toBeInTheDocument();
  });

  it("is shown where it has no place on the page", async () => {
    drafts.records.push({
      id: "r1",
      page: "p-plan",
      version: 1,
      draft: { title: { text: "Old words", read: "Plan" }, runs: [] },
    });
    await open({ ...PLAN, trashedAt: "2026-12-01T00:00:00Z" });

    expect(
      await screen.findByText("Writing that has no place on this page"),
    ).toBeInTheDocument();
  });

  it("is listed on the home by its page's title, to discard", async () => {
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[PLAN]}
          pins={[]}
          people={[
            { id: "alice", name: "Alice", you: true, bot: false, owner: false },
          ]}
          teams={[]}
          timeZone="UTC"
          mayWrite
        />
        <OrgCoworkHome
          org="acme"
          pages={[]}
          names={{}}
          now="2026-12-27T00:00:00Z"
          timeZone="UTC"
          partial={false}
        />
      </LocaleProvider>,
    );

    fireEvent.click(await screen.findByRole("button", { name: "Discard" }));

    expect(
      screen.getByRole("region", { name: "Unsaved writing" }),
    ).toHaveTextContent("Launch plan");
    await waitFor(() =>
      expect(drafts.store.discard).toHaveBeenCalledWith("p-plan"),
    );
  });
});
