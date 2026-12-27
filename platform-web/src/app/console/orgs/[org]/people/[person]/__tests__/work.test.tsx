import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import PersonPage from "@/app/console/orgs/[org]/people/[person]/page";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  aliceMembership,
  answerPermissionChecks,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", async () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/people/alice",
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

const item = (id: string, title: string, state: string, context?: string) => ({
  id,
  assignee: aliceMembership.userGrn,
  givenBy: "grn:root/iam/user/someone-else",
  title,
  ...(context ? { context } : {}),
  state,
  createdAt: "2026-12-13T00:00:00Z",
  updatedAt: "2026-12-13T00:00:00Z",
});

function answerWork(items: unknown[], assignee?: (url: URL) => void) {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/work-items`, ({ request }) => {
      assignee?.(new URL(request.url));
      return HttpResponse.json({ items });
    }),
    http.get(`${API_URL}/v1/orgs/acme/presence`, () =>
      HttpResponse.json({
        entries: [
          {
            who: aliceMembership.userGrn,
            status: "online",
            seenAt: "2026-12-13T00:00:00Z",
          },
        ],
      }),
    ),
  );
}

const render = () =>
  renderServerComponent(
    PersonPage({ params: Promise.resolve({ org: "acme", person: "alice" }) }),
    {
      wrapper: ({ children }) => (
        <LocaleProvider locale={language.value}>
          <TooltipProvider>{children}</TooltipProvider>
        </LocaleProvider>
      ),
    },
  );

describe("a person's Working on", () => {
  it("shows the person's dot and what they were given, asking for them alone", async () => {
    language.value = "en";
    let asked = "";
    answerWork(
      [
        item("w1", "garam 0.1 release notes", "working", "Docs · editing now"),
        item("w2", "Store card image", "waiting"),
      ],
      (url) => (asked = url.searchParams.get("assignee") ?? ""),
    );
    await render();

    expect(asked).toBe(aliceMembership.userGrn);
    expect(screen.getByText("Online")).toBeInTheDocument();
    const section = screen.getByRole("region", { name: "Working on" });
    expect(within(section).getByText("garam 0.1 release notes")).toBeVisible();
    expect(within(section).getByText("Docs · editing now")).toBeVisible();
    expect(within(section).getByText("Waiting")).toBeVisible();
    expect(section.querySelectorAll("li time")).toHaveLength(2);
  });

  it("says when nothing was given", async () => {
    language.value = "en";
    answerWork([]);
    await render();
    expect(screen.getByText("Nothing has been given yet.")).toBeVisible();
  });

  it("says a refused read of the work, never an empty list", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/work-items`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await render();
    expect(
      screen.getByText("You can't view what this person was given."),
    ).toBeVisible();
    expect(screen.queryByText("Nothing has been given yet.")).toBeNull();
  });

  it("says a refused presence read in the header, not as offline", async () => {
    language.value = "en";
    answerWork([]);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/presence`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await render();
    expect(screen.getByText("You can't see who is online.")).toBeVisible();
    expect(screen.queryByText("Offline")).toBeNull();
  });

  it("offers giving work only to a caller who may give it", async () => {
    language.value = "en";
    answerWork([]);
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:work.give" ? "deny" : "allow",
      ),
    );
    await render();
    expect(screen.queryByRole("form", { name: "Give work" })).toBeNull();
  });

  it("gives work from the form to the person's page", async () => {
    language.value = "en";
    answerWork([]);
    let sent: unknown;
    server.use(
      http.post(`${API_URL}/v1/orgs/acme/work-items`, async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json(item("w9", "Review", "working"), {
          status: 201,
        });
      }),
    );
    await render();

    const form = screen.getByRole("form", { name: "Give work" });
    await userEvent.type(
      within(form).getByLabelText("What needs doing"),
      "Review",
    );
    await userEvent.type(
      within(form).getByLabelText("Where it belongs (optional)"),
      "release › Deliver",
    );
    await userEvent.click(
      within(form).getByRole("button", { name: "Give work" }),
    );

    await waitFor(() =>
      expect(sent).toEqual({
        assignee: aliceMembership.userGrn,
        title: "Review",
        context: "release › Deliver",
      }),
    );
  });

  it("moves an item of the caller's own", async () => {
    language.value = "en";
    answerWork([item("w1", "Mine to move", "working")]);
    let moved: unknown;
    server.use(
      http.patch(
        `${API_URL}/v1/orgs/acme/work-items/w1`,
        async ({ request }) => {
          moved = await request.json();
          return HttpResponse.json(item("w1", "Mine to move", "done"));
        },
      ),
    );
    await render();

    await userEvent.click(screen.getByRole("button", { name: "Mark done" }));
    await waitFor(() => expect(moved).toEqual({ state: "done" }));
  });

  it("offers moving an item only to a caller who may update work", async () => {
    language.value = "en";
    answerWork([item("w1", "Mine to move", "working")]);
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:work.update" ? "deny" : "allow",
      ),
    );
    await render();

    expect(screen.getByText("Mine to move")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Mark done" })).toBeNull();
  });

  it("words the section in Korean", async () => {
    language.value = "ko";
    answerWork([item("w1", "릴리스 노트", "working")]);
    await render();
    expect(screen.getByRole("region", { name: "하는 일" })).toBeVisible();
    expect(screen.getByText("진행 중")).toBeVisible();
    expect(screen.getByText("접속 중")).toBeVisible();
  });
});
