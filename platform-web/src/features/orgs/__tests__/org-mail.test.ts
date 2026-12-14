import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { sendOrgMail } from "@/features/orgs/actions";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: vi.fn() }));

function form(entries: Record<string, string>): FormData {
  const data = new FormData();
  for (const [key, value] of Object.entries(entries)) data.set(key, value);
  return data;
}

describe("sendOrgMail", () => {
  it("posts the trimmed subject and message and says how many members it reached", async () => {
    let body: unknown;
    server.use(
      http.post(`${API_URL}/orgs/acme/mail`, async ({ request }) => {
        body = await request.json();
        return HttpResponse.json(
          {
            id: "k-1",
            subject: "Freeze",
            sentAt: "2026-12-13T00:00:00Z",
            recipients: 3,
          },
          { status: 201 },
        );
      }),
    );

    const state = await sendOrgMail(
      { status: "idle" },
      form({ org: "acme", subject: "  Freeze ", body: " No ships. " }),
    );

    expect(state).toEqual({ status: "done", recipients: 3 });
    expect(body).toEqual({ subject: "Freeze", body: "No ships." });
  });

  it("refuses an empty subject without calling garam", async () => {
    const state = await sendOrgMail(
      { status: "idle" },
      form({ org: "acme", subject: "  ", body: "x" }),
    );

    expect(state.status).toBe("error");
  });

  it("says garam's refusal and keeps the dialog open", async () => {
    server.use(
      http.post(`${API_URL}/orgs/acme/mail`, () =>
        HttpResponse.json(
          { kind: "permission_denied", message: "no" },
          { status: 403 },
        ),
      ),
    );

    const state = await sendOrgMail(
      { status: "idle" },
      form({ org: "acme", subject: "Freeze", body: "x" }),
    );

    expect(state.status).toBe("error");
  });
});
