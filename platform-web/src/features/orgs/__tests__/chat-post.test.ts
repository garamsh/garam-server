import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { postChatMessage } from "@/features/orgs/api/chat-writes";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: vi.fn() }));

const post = () => {
  const data = new FormData();
  data.set("org", "acme");
  data.set("to", "grn:acme/iam/bot/loa");
  data.set("body", "hi");
  return postChatMessage({ status: "idle" }, data);
};

const answer = (reply: () => Response) =>
  server.use(http.post(`${API_URL}/v1/orgs/acme/chat/messages`, reply));

describe("postChatMessage", () => {
  it.each([
    ["no answer", () => HttpResponse.error()],
    ["a bad gateway", () => new HttpResponse(null, { status: 502 })],
    ["an outage", () => problem(503, "unavailable", "down")],
    ["a gateway's time out", () => new HttpResponse(null, { status: 504 })],
  ])("says the message may have been kept on %s", async (_, reply) => {
    answer(reply);

    await expect(post()).resolves.toEqual({ status: "unanswered" });
  });

  it("says a refusal as one", async () => {
    answer(() => problem(403, "permission_denied", "no"));

    await expect(post()).resolves.toMatchObject({ status: "error" });
  });
});
