import { delay, HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { newestMessage } from "@/app/console/orgs/[org]/chat/_components/newest-message";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

const BOT = "grn:acme/iam/bot/loa";

const message = (id: string) => ({
  id,
  kind: "chat",
  sender: BOT,
  recipient: "grn:root/iam/user/alice",
  toGroup: false,
  body: "hi",
  sentAt: "2026-12-13T09:00:00Z",
});

function answer(reply: () => Response | Promise<Response>) {
  const seen: URL[] = [];
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/chat/messages`, ({ request }) => {
      seen.push(new URL(request.url));
      return reply();
    }),
  );
  return seen;
}

afterEach(() => vi.restoreAllMocks());

describe("newestMessage", () => {
  it("answers the conversation's newest message, or empty for none", async () => {
    const seen = answer(() =>
      HttpResponse.json({
        messages: [message("1"), message("2")],
        canPost: true,
      }),
    );
    await expect(newestMessage("acme", BOT)).resolves.toBe("2");
    expect(seen[0].searchParams.get("with")).toBe(BOT);

    answer(() => HttpResponse.json({ messages: [], canPost: true }));
    await expect(newestMessage("acme", BOT)).resolves.toBe("");
  });

  it.each([
    ["", BOT],
    ["acme", ""],
    [undefined, BOT],
    ["acme", { grn: BOT }],
  ])("asks nothing for %j and %j", async (org, withGrn) => {
    const seen = answer(() => HttpResponse.json({ messages: [] }));

    // A Server Action's arguments are whatever the request carried.
    await expect(
      newestMessage(org as string, withGrn as string),
    ).resolves.toBeNull();
    expect(seen).toHaveLength(0);
  });

  it.each([
    ["a refusal", () => problem(403, "permission_denied", "no")],
    ["a server error", () => problem(500, "internal", "boom")],
    ["an outage", () => problem(503, "unavailable", "down")],
    ["no answer", () => HttpResponse.error()],
    ["another shape", () => HttpResponse.json({ messages: "?" })],
  ])("answers null on %s", async (_, reply) => {
    answer(reply);

    await expect(newestMessage("acme", BOT)).resolves.toBeNull();
  });

  it("gives the platform five seconds, and answers null after them", async () => {
    const timeout = vi.spyOn(AbortSignal, "timeout").mockImplementation(() => {
      const control = new AbortController();
      setTimeout(() => control.abort(), 20);
      return control.signal;
    });
    answer(async () => {
      await delay("infinite");
      return HttpResponse.json({});
    });

    await expect(newestMessage("acme", BOT)).resolves.toBeNull();
    expect(timeout).toHaveBeenCalledWith(5_000);
  });
});
