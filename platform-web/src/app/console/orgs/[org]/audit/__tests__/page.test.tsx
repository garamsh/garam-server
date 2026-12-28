import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import AuditPage from "@/app/console/orgs/[org]/audit/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  collapsedDenial,
  guardrailCreated,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/audit",
  useSearchParams: () => new URLSearchParams(),
}));

const RECORDS = `${API_URL}/v1/orgs/acme/audit-records`;
const EVENTS = `${API_URL}/v1/orgs/acme/events`;
const OPENINGS = `${API_URL}/v1/orgs/acme/registered-bot-access`;

function renderAudit() {
  return renderServerComponent(
    AuditPage({ params: Promise.resolve({ org: "acme" }) }),
    { wrapper: TooltipProvider },
  );
}

const refuse = () => problem(403, "denied", "no");

/** The row whose title is `title`. */
function row(title: string | RegExp) {
  const found = screen
    .getByText(title)
    .closest<HTMLElement>('[data-slot="settings-row"]');
  if (!found) throw new Error(`no row titled ${title}`);
  return found;
}

const joined = {
  id: "e1",
  kind: "member_joined",
  who: "grn:root/iam/user/alice",
  whoName: "Alice",
  detail: "member",
  at: "2026-05-02T12:00:00Z",
};

describe("the access log", () => {
  it("says each record in words, with what came of it", async () => {
    await renderAudit();

    const denial = row("Project: delete");
    expect(denial).toHaveTextContent(
      "Former member, Frontend, Refused, 3 times",
    );
    expect(denial).not.toHaveTextContent(/grn:|bob/);
    expect(row("40 not stored on 2026-05-01")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Show older records" }),
    ).not.toBeInTheDocument();
  });

  it("says a trial as one, never as what was refused or done", async () => {
    server.use(
      http.get(RECORDS, () =>
        HttpResponse.json({
          records: [
            {
              ...collapsedDenial,
              id: 90,
              kind: "trial",
              outcome: "tried",
              count: 2,
              policyIds: [],
              trial: {
                by: "grn:root/iam/user/bob",
                now: "allow",
                applied: "deny",
              },
            },
          ],
        }),
      ),
    );

    await renderAudit();

    const trial = row("Trial: Project: delete");
    expect(trial).toHaveTextContent(
      "asked by Former member, now allowed, after saving denied, 2 times",
    );
    expect(trial).not.toHaveTextContent(/Refused|tried|grn:/);
  });

  it("mixes the organization's events into the records by time", async () => {
    server.use(
      http.get(RECORDS, () =>
        HttpResponse.json({ records: [collapsedDenial] }),
      ),
      http.get(EVENTS, () => HttpResponse.json({ events: [joined] })),
    );

    await renderAudit();

    expect(
      row(/Alice joined/).compareDocumentPosition(row("Project: delete")) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("leaves out an event of a kind it does not know, and no other", async () => {
    server.use(
      http.get(EVENTS, () =>
        HttpResponse.json({
          events: [{ ...joined, id: "e2", kind: "added_later" }, joined],
        }),
      ),
    );

    await renderAudit();

    expect(row(/Alice joined/)).toBeInTheDocument();
    expect(screen.queryByText(/added_later/)).not.toBeInTheDocument();
  });

  it("lists who opened a registered bot", async () => {
    server.use(
      http.get(OPENINGS, () =>
        HttpResponse.json({
          entries: [
            {
              id: "o1",
              bot: "grn:acme/iam/registered-bot/ops",
              botName: "Ops",
              actor: "owner",
              target: "mailbox",
              openedAt: "2026-05-02T09:00:00Z",
              recordedAt: "2026-05-02T09:00:00Z",
            },
          ],
        }),
      ),
    );

    await renderAudit();

    expect(row("Opened Ops’s inbox")).toHaveTextContent("The owner");
  });

  it("folds the checks an app made until they are asked for", async () => {
    server.use(
      http.get(RECORDS, () =>
        HttpResponse.json({
          records: [
            {
              ...collapsedDenial,
              id: 77,
              subject: "grn:acme/iam/installation/codehub",
              action: "iam:bot.host",
            },
            guardrailCreated,
          ],
        }),
      ),
    );
    const user = userEvent.setup();

    await renderAudit();

    expect(screen.queryByText("Bot: host")).not.toBeInTheDocument();
    await user.click(
      screen.getByRole("button", {
        name: "Show checks made by connectors (1)",
      }),
    );
    expect(screen.getByText("Bot: host")).toBeInTheDocument();
  });

  it("reads the older records and adds them below", async () => {
    server.use(
      http.get(RECORDS, ({ request }) => {
        const token = new URL(request.url).searchParams.get("pageToken");
        return HttpResponse.json(
          token === "next-1"
            ? {
                records: [
                  { ...collapsedDenial, lastAt: "2026-04-01T00:00:00Z" },
                ],
              }
            : { records: [guardrailCreated], nextPageToken: "next-1" },
        );
      }),
    );
    const user = userEvent.setup();
    await renderAudit();
    const log = () => screen.getByRole("region", { name: "Audit records" });

    await user.click(
      within(log()).getByRole("button", { name: "Show older records" }),
    );

    expect(await screen.findByText("Project: delete")).toBeInTheDocument();
    expect(screen.getByText("Write permission rules")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Show older records" }),
    ).not.toBeInTheDocument();
  });

  it("says one list is refused and keeps the other's rows", async () => {
    server.use(
      http.get(RECORDS, refuse),
      http.get(EVENTS, () => HttpResponse.json({ events: [joined] })),
    );

    await renderAudit();

    expect(screen.getByRole("alert")).toHaveTextContent(
      "You can't view this organization's audit records",
    );
    expect(row(/Alice joined/)).toBeInTheDocument();
  });

  it("says the API did not answer, never that there is nothing", async () => {
    server.use(
      http.get(RECORDS, () =>
        problem(504, "deadline_exceeded", "no answer in time"),
      ),
      http.get(EVENTS, () => HttpResponse.error()),
    );

    await renderAudit();

    expect(screen.getByRole("alert")).toBeInTheDocument();
    expect(screen.queryByText("No records.")).not.toBeInTheDocument();
  });

  it("says an empty log is empty", async () => {
    server.use(http.get(RECORDS, () => HttpResponse.json({ records: [] })));

    await renderAudit();

    expect(screen.getByText("No records.")).toBeInTheDocument();
  });

  it("renders not-found when the organization is not the caller's", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme`, refuse),
      http.get(RECORDS, refuse),
    );

    await expect(renderAudit()).rejects.toThrow("NEXT_NOT_FOUND");
  });
});
