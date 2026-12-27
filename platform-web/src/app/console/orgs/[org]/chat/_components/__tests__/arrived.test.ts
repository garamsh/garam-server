import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";

import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

import { arrived } from "../arrived";

const BOT = "grn:acme/iam/bot/loa";

describe("arrived", () => {
  it("finds a message by its name in what garam answers", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/messages`, () =>
        HttpResponse.json({
          messages: [
            {
              id: "1",
              kind: "chat",
              sender: "grn:root/iam/user/alice",
              recipient: BOT,
              toGroup: false,
              body: "hi",
              requestId: "kept",
              sentAt: "2026-12-13T09:00:00Z",
            },
          ],
          canPost: true,
        }),
      ),
    );
    const sent = { to: BOT, body: "hi" };

    await expect(arrived("acme", { ...sent, requestId: "kept" })).resolves.toBe(
      true,
    );
    await expect(
      arrived("acme", { ...sent, requestId: "other" }),
    ).resolves.toBe(false);
  });
});
