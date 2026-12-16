import { cleanup, screen, within } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import OrgMailPage from "@/app/console/orgs/[org]/mail/page";
import { API_URL } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));

const params = { params: Promise.resolve({ org: "acme" }) };

const mail = (id: string, org: string, subject: string) => ({
  id,
  org: `grn:root/iam/org/${org}`,
  orgName: org === "acme" ? "Acme" : "Globex",
  sender: "grn:root/iam/user/sam",
  senderName: "Sam",
  subject,
  body: "Closed on Friday.\nSee you Monday.",
  sentAt: "2026-12-13T09:00:00Z",
});

function answer(list: unknown[]) {
  server.use(
    http.get(`${API_URL}/v1/me/org-mail`, () =>
      HttpResponse.json({ mail: list }),
    ),
  );
}

describe("the mail an administrator sent to every member", () => {
  it("lists this organization's mail, newest first, and none of another's", async () => {
    language.value = "en";
    answer([
      mail("m2", "acme", "Office closed"),
      mail("m3", "globex", "Globex only"),
      mail("m1", "acme", "Welcome"),
    ]);

    await renderServerComponent(OrgMailPage(params));

    const list = screen.getByRole("list", { name: "Mail to every member" });
    const items = within(list).getAllByRole("listitem");
    expect(
      items.map((item) => within(item).getByRole("heading").textContent),
    ).toEqual(["Office closed", "Welcome"]);
    expect(within(items[0]).getByText(/From Sam/)).toBeInTheDocument();
    expect(within(items[0]).getByText(/See you Monday/)).toBeInTheDocument();
    expect(screen.queryByText("Globex only")).toBeNull();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("pages to older mail by the oldest mail held, and back to the newest", async () => {
    language.value = "en";
    const seen: string[] = [];
    server.use(
      http.get(`${API_URL}/v1/me/org-mail`, ({ request }) => {
        const url = new URL(request.url);
        seen.push(
          `${url.searchParams.get("before")}|${url.searchParams.get("beforeId")}`,
        );
        return HttpResponse.json({
          mail: url.searchParams.has("before")
            ? [mail("m0", "acme", "Oldest")]
            : Array.from({ length: 100 }, (_, i) => ({
                ...mail(`n${i}`, "acme", `Mail ${i}`),
                sentAt: `2026-12-13T09:${String(59 - (i % 60)).padStart(2, "0")}:00Z`,
              })),
        });
      }),
    );

    await renderServerComponent(OrgMailPage(params));
    const older = screen.getByRole("link", { name: "Show older" });
    const href = new URL(older.getAttribute("href") ?? "", "http://x");
    expect(href.pathname).toBe("/console/orgs/acme/mail");
    expect(href.searchParams.get("beforeId")).toBe("n99");
    expect(
      screen.queryByRole("link", { name: "Back to the newest" }),
    ).toBeNull();
    cleanup();

    await renderServerComponent(
      OrgMailPage({
        ...params,
        searchParams: Promise.resolve({
          before: href.searchParams.get("before") ?? "",
          beforeId: "n99",
        }),
      }),
    );
    expect(screen.getByText("Oldest")).toBeInTheDocument();
    expect(seen[1]).toBe(`${href.searchParams.get("before")}|n99`);
    expect(screen.queryByRole("link", { name: "Show older" })).toBeNull();
    expect(
      screen.getByRole("link", { name: "Back to the newest" }),
    ).toHaveAttribute("href", "/console/orgs/acme/mail");
  });

  it("says when no one has mailed every member", async () => {
    language.value = "en";
    answer([mail("m3", "globex", "Globex only")]);

    await renderServerComponent(OrgMailPage(params));

    expect(
      screen.getByText("No one has mailed every member yet."),
    ).toBeInTheDocument();
  });

  it("says an unanswered read rather than showing it empty", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/me/org-mail`, () => HttpResponse.error()),
    );

    await renderServerComponent(OrgMailPage(params));

    expect(screen.getByText(/could not be read/)).toBeInTheDocument();
    expect(
      screen.queryByText("No one has mailed every member yet."),
    ).toBeNull();
  });

  it("is in Korean", async () => {
    language.value = "ko";
    answer([mail("m1", "acme", "휴무 안내")]);

    await renderServerComponent(OrgMailPage(params));

    expect(
      screen.getByRole("list", { name: "모든 구성원에게 온 메일" }),
    ).toBeInTheDocument();
    expect(screen.getByText(/Sam 님이 보냄/)).toBeInTheDocument();
    language.value = "en";
  });
});
