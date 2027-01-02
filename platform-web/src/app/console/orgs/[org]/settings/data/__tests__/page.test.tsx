import { act, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { useEffect, type ReactNode } from "react";
import { hydrateRoot } from "react-dom/client";
import { renderToString } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import CompanyDataPage from "@/app/console/orgs/[org]/settings/data/page";
import {
  CompanyData,
  PREPARING_MS,
} from "@/app/console/orgs/[org]/settings/data/_components/company-data";
import { rememberPress } from "@/app/console/orgs/[org]/settings/data/_components/remembered-press";
import type { OrgExport } from "@/features/orgs";
import { prepareOrgExport } from "@/features/orgs/actions";
import type { Locale } from "@/lib/locale";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { API_URL, alice } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

const said = vi.hoisted(() => ({ locale: "en" as Locale }));
const refresh = vi.hoisted(() => vi.fn());

vi.mock("next/navigation", async (original) => ({
  ...(await original<typeof import("next/navigation")>()),
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ refresh }),
  usePathname: () => "/console/orgs/acme/settings/data",
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => said.locale,
}));
vi.mock("@/lib/time-zone-server", () => ({ readTimeZone: async () => "UTC" }));

const EXPORTS = `${API_URL}/v1/orgs/acme/exports`;
const PAGE = "/console/orgs/acme/settings/data";
const ID = "0190f3a1-0000-7000-8000-000000000001";

const mine = (over: Partial<OrgExport> = {}): OrgExport => ({
  id: ID,
  state: "ready",
  requestedBy: { grn: alice.grn, name: "Alice" },
  requestedAt: "2026-12-30T09:00:00Z",
  ...over,
});

const listed = (...exports: OrgExport[]) =>
  server.use(http.get(EXPORTS, () => HttpResponse.json({ exports })));

function draw(query: Record<string, string> = {}) {
  const address = new URLSearchParams(query);
  window.history.replaceState(null, "", `${PAGE}?${address}`);
  return renderServerComponent(
    CompanyDataPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve(query),
    }),
    {
      wrapper: ({ children }) => (
        <LocaleProvider locale={said.locale}>{children}</LocaleProvider>
      ),
    },
  );
}

/** Counts what is asked to be prepared, answered with `answer`. */
function prepared(answer: () => Response) {
  const asked = vi.fn();
  server.use(
    http.post(EXPORTS, () => {
      asked();
      return answer();
    }),
  );
  return asked;
}

const old = () =>
  problem(403, "permission_denied", "old", { reason: "sign_in_again" });
const taken = () =>
  HttpResponse.json(mine({ state: "preparing" }), { status: 201 });

const prepare = () => screen.getByRole("button", { name: "Prepare download" });

beforeEach(() => {
  said.locale = "en";
  refresh.mockClear();
});
afterEach(() => {
  window.sessionStorage.clear();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("the company's data", () => {
  it("says what one file holds, what it does not and who is told", async () => {
    await draw();

    expect(
      screen.getByRole("heading", { level: 1, name: "Company data" }),
    ).toBeInTheDocument();
    for (const words of [
      "One file with members, permissions, records, team documents and tasks, and mail sent to or from company addresses. It includes team content you cannot normally open.",
      "Not included: chats and messages, personal documents, records of bots on members' computers, and bot keys and passwords.",
      "Every owner and admin is told when someone prepares or downloads it.",
    ]) {
      expect(screen.getByText(words)).toBeInTheDocument();
    }
    expect(prepare()).toBeEnabled();
  });

  it("says it in Korean", async () => {
    said.locale = "ko";
    listed(mine({ state: "preparing" }));
    await draw();

    for (const words of [
      "회사 자료",
      "구성원, 권한, 기록, 팀의 문서와 할 일, 회사 주소로 오간 메일이 한 파일에 들어갑니다. 평소에 열 수 없는 팀 자료도 들어갑니다.",
      "채팅과 메시지, 개인 문서, 구성원의 컴퓨터에 있는 봇의 기록, 봇의 열쇠와 비밀번호는 들어가지 않습니다.",
      "누군가 준비하거나 내려받으면 모든 소유자와 관리자에게 알립니다.",
      "차례를 기다립니다",
    ]) {
      expect(screen.getByText(words)).toBeInTheDocument();
    }
  });

  it.each([
    ["who is no owner", () => problem(403, "permission_denied", "no")],
    [
      "a garam that keeps no files",
      () =>
        problem(409, "failed_precondition", "none", {
          reason: "org_export_unconfigured",
        }),
    ],
  ])("is no page for %s", async (_, answer) => {
    server.use(http.get(EXPORTS, answer));

    await expect(draw()).rejects.toThrow("NEXT_NOT_FOUND");
  });

  it("says a list garam did not answer, and offers nothing", async () => {
    server.use(http.get(EXPORTS, () => HttpResponse.error()));
    await draw();

    expect(screen.getByRole("alert")).toHaveTextContent("Cannot reach the API");
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("leads to the older downloads", async () => {
    server.use(
      http.get(EXPORTS, ({ request }) => {
        const token = new URL(request.url).searchParams.get("pageToken");
        return HttpResponse.json(
          token === "t/1"
            ? { exports: [mine({ state: "canceled" })] }
            : { exports: [mine()], nextPageToken: "t/1" },
        );
      }),
    );
    const { unmount } = await draw();
    const older = screen.getByRole("link", { name: "Older downloads" });
    expect(older).toHaveAttribute("href", `${PAGE}?after=t%2F1`);
    unmount();

    await draw({ after: "t/1" });

    expect(screen.getByText("Canceled")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Older downloads" })).toBeNull();
  });
});

describe("a download in the list", () => {
  it.each<[string, Partial<OrgExport>, string]>([
    ["waiting", { state: "preparing" }, "Waiting to start"],
    [
      "being prepared",
      { state: "preparing", startedAt: "2026-12-30T09:01:00Z" },
      "Preparing",
    ],
    ["ready", { expiresAt: "2027-01-02T10:00:00Z" }, "Until Jan 2, 2027"],
    ["failed", { state: "failed" }, "Could not be prepared"],
    ["canceled", { state: "canceled" }, "Canceled"],
    [
      "deleted",
      { state: "deleted", deletedAt: "2027-01-02T10:00:00Z" },
      "Deleted on Jan 2, 2027",
    ],
    [
      "in a state added later",
      { state: "sealed" as OrgExport["state"] },
      "Unknown state",
    ],
  ])("%s says how it stands", async (_, over, words) => {
    listed(mine({ size: 3 * 1024 ** 3, ...over }));
    await draw();

    const row = screen.getByRole("listitem");
    expect(row).toHaveTextContent("Dec 30, 2026");
    expect(row).toHaveTextContent("Requested by Alice · 3.0 GiB");
    expect(row).toHaveTextContent(words);
  });

  it("is downloaded by who asked, from an address nothing prefetches", async () => {
    listed(mine());
    await draw();

    expect(screen.getByRole("link", { name: /^Download:/ })).toHaveAttribute(
      "href",
      `${PAGE}/${ID}/file`,
    );
  });

  it("offers another owner the deletion alone", async () => {
    listed(
      mine({ requestedBy: { grn: "grn:root/iam/user/bob", name: "Bob" } }),
    );
    await draw();

    expect(screen.queryByRole("link", { name: /^Download:/ })).toBeNull();
    expect(screen.getByRole("listitem")).toHaveTextContent(
      "Only who requested it can download it",
    );
    expect(
      screen.getByRole("button", { name: /^Delete:/ }),
    ).toBeInTheDocument();
  });

  it.each(["canceled", "deleted", "sealed"])(
    "offers no press where it is %s",
    async (state) => {
      listed(mine({ state: state as OrgExport["state"] }));
      await draw();

      const row = within(screen.getByRole("listitem"));
      expect(row.queryByRole("button")).toBeNull();
      expect(row.queryByRole("link")).toBeNull();
    },
  );

  it("leads to what could not be put in, where something was left out", async () => {
    listed(mine({ passedCount: 3 }), mine({ id: "whole", passedCount: 0 }));
    await draw();

    const [first, second] = screen.getAllByRole("listitem");
    expect(first).toHaveTextContent("3 items could not be included");
    expect(
      within(first).getByRole("link", { name: /^See which/ }),
    ).toHaveAttribute("href", `${PAGE}/${ID}`);
    expect(second).not.toHaveTextContent("could not be included");
  });

  it("is canceled while it is prepared, and nothing else is prepared then", async () => {
    listed(mine({ state: "preparing" }), mine({ id: "f", state: "failed" }));
    const canceled = vi.fn();
    server.use(
      http.post(`${EXPORTS}/${ID}/cancellation`, () => {
        canceled();
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    await draw();
    expect(prepare()).toBeDisabled();
    expect(screen.queryByRole("button", { name: /^Try again:/ })).toBeNull();

    await user.click(screen.getByRole("button", { name: /^Cancel:/ }));

    await vi.waitFor(() => expect(canceled).toHaveBeenCalledOnce());
  });

  it("is deleted once the person says so", async () => {
    listed(mine());
    const deleted = vi.fn();
    server.use(
      http.delete(`${EXPORTS}/${ID}`, () => {
        deleted();
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    await draw();

    await user.click(screen.getByRole("button", { name: /^Delete:/ }));
    const dialog = await screen.findByRole("alertdialog", {
      name: "Delete this file?",
    });
    expect(deleted).not.toHaveBeenCalled();
    await user.click(within(dialog).getByRole("button", { name: "Delete" }));

    await vi.waitFor(() => expect(deleted).toHaveBeenCalledOnce());
  });

  it("is read again while it is prepared, and not once it is ready", async () => {
    vi.useFakeTimers();
    listed(mine({ state: "preparing" }));
    const { unmount } = await draw();
    act(() => vi.advanceTimersByTime(PREPARING_MS));
    expect(refresh).toHaveBeenCalledOnce();
    unmount();

    listed(mine());
    await draw();
    act(() => vi.advanceTimersByTime(3 * PREPARING_MS));

    expect(refresh).toHaveBeenCalledOnce();
  });
});

describe("a press", () => {
  it.each([
    ["prepares", () => {}, "Prepare download"],
    [
      "tries again",
      () => listed(mine({ state: "failed" })),
      "Try again: Dec 30, 2026, 9:00 AM",
    ],
  ])("%s a download", async (_, set, name) => {
    set();
    const asked = prepared(taken);
    const user = userEvent.setup();
    await draw();

    await user.click(screen.getByRole("button", { name }));

    await vi.waitFor(() => expect(asked).toHaveBeenCalledOnce());
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("garam refuses is said, and not gone on with later", async () => {
    const asked = prepared(() =>
      problem(429, "resource_exhausted", "limit", {
        reason: "org_export_limit",
      }),
    );
    const user = userEvent.setup();
    const { unmount } = await draw();
    await user.click(prepare());
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "3 files were already started in the last 24 hours.",
    );
    // Nothing is left for a later visit to go on with.
    await vi.waitFor(() => expect(window.sessionStorage).toHaveLength(0));
    unmount();

    await draw({ resume: "prepare" });

    expect(asked).toHaveBeenCalledOnce();
  });

  it("goes on after the sign-in it was sent to, once", async () => {
    let answer = old;
    const asked = prepared(() => answer());
    const user = userEvent.setup();
    const left = await draw();
    await user.click(prepare());
    // The router's own redirect; the test's stands in for it as a throw.
    await vi.waitFor(() => expect(asked).toHaveBeenCalledOnce());
    left.unmount();

    answer = taken;
    const back = await draw({ resume: "prepare" });
    await vi.waitFor(() => expect(asked).toHaveBeenCalledTimes(2));
    expect(window.location.search).toBe("");
    back.unmount();

    await draw({ resume: "prepare" });
    expect(asked).toHaveBeenCalledTimes(2);
  });

  // The router follows the history from its own effect, which runs after
  // those of what it holds. An address changed before that comes back.
  it("takes the press out of the address once the router follows it", async () => {
    const followed: unknown[] = [];
    function Router({ children }: { children: ReactNode }) {
      useEffect(() => {
        const replace = vi.spyOn(window.history, "replaceState");
        replace.mockImplementation((_state, _unused, url) => {
          followed.push(url);
        });
      }, []);
      return children;
    }
    window.history.replaceState(null, "", `${PAGE}?resume=prepare`);
    const tree = (
      <Router>
        <LocaleProvider locale="en">
          <CompanyData org="acme" rows={[]} />
        </LocaleProvider>
      </Router>
    );
    const host = document.createElement("div");
    host.innerHTML = renderToString(tree);

    const root = await act(async () => hydrateRoot(host, tree));

    expect(followed).toEqual([PAGE]);
    act(() => root.unmount());
  });

  it("with an old sign-in is sent to sign in and back to the page", async () => {
    prepared(old);

    await expect(prepareOrgExport("acme")).rejects.toThrow(
      `NEXT_REDIRECT:/auth/sign-in?${new URLSearchParams({
        next: `${PAGE}?resume=prepare`,
        again: "1",
      })}`,
    );
  });

  it("to download goes on after a sign-in with the same file", async () => {
    listed(mine());
    const followed: string[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      followed.push(new URL(this.href).pathname);
    });
    const user = userEvent.setup();
    const { unmount } = await draw();
    const link = screen.getByRole("link", { name: /^Download:/ });
    link.addEventListener("click", (event) => event.preventDefault());
    await user.click(link);
    unmount();

    const other = await draw({ resume: "another" });
    expect(followed).toEqual([]);
    other.unmount();

    const again = await draw();
    const same = screen.getByRole("link", { name: /^Download:/ });
    same.addEventListener("click", (event) => event.preventDefault());
    await user.click(same);
    again.unmount();
    await draw({ resume: ID });

    expect(followed).toEqual([`${PAGE}/${ID}/file`]);
  });

  it("to download waits for the document to have loaded", async () => {
    listed(mine());
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    const state = vi.spyOn(document, "readyState", "get");
    state.mockReturnValue("interactive");
    rememberPress("acme", { act: "download", id: ID });

    await draw({ resume: ID });
    await vi.waitFor(() => expect(window.location.search).toBe(""));
    expect(click).not.toHaveBeenCalled();

    state.mockReturnValue("complete");
    window.dispatchEvent(new Event("load"));

    expect(click).toHaveBeenCalledOnce();
  });

  it("an address alone names does nothing", async () => {
    listed(mine());
    const asked = prepared(taken);
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click");

    const { unmount } = await draw({ resume: "prepare" });
    unmount();
    await draw({ resume: ID });

    expect(asked).not.toHaveBeenCalled();
    expect(click).not.toHaveBeenCalled();
    expect(window.location.search).toBe("");
  });

  it("says a download that did not begin", async () => {
    listed(mine());
    await draw({ refused: "1" });

    expect(screen.getByRole("alert")).toHaveTextContent(
      "The download did not start.",
    );
  });
});
