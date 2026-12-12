import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";

import {
  readNotifications,
  setNotification,
} from "@/features/auth/api/notification-preferences";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

const held = {
  notifications: { chats: true, handOffs: true, faults: true, email: false },
  language: "system",
};

describe("the member's notification preferences", () => {
  it("reads what the platform holds", async () => {
    server.use(
      http.get(`${API_URL}/me/preferences`, () => HttpResponse.json(held)),
    );

    expect(await readNotifications()).toEqual({
      status: "ok",
      notifications: held.notifications,
    });
  });

  it("writes the one kind named and answers what the platform now holds", async () => {
    const bodies: unknown[] = [];
    server.use(
      http.patch(`${API_URL}/me/preferences`, async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({
          ...held,
          notifications: { ...held.notifications, email: true },
        });
      }),
    );

    const saved = await setNotification("email", true);

    expect(bodies).toEqual([{ notifications: { email: true } }]);
    expect(saved).toEqual({
      status: "ok",
      notifications: { ...held.notifications, email: true },
    });
  });

  it("refuses a kind it does not know without asking the platform", async () => {
    const asked: string[] = [];
    server.use(
      http.patch(`${API_URL}/me/preferences`, () => {
        asked.push("patch");
        return HttpResponse.json(held);
      }),
    );

    expect(
      await setNotification("language" as unknown as "email", true),
    ).toEqual({ status: "unavailable" });
    expect(asked).toEqual([]);
  });

  it("says it is unavailable when the platform refuses the read or the write", async () => {
    server.use(
      http.get(`${API_URL}/me/preferences`, () =>
        HttpResponse.json(
          { kind: "internal", message: "down" },
          { status: 500 },
        ),
      ),
      http.patch(`${API_URL}/me/preferences`, () =>
        HttpResponse.json(
          { kind: "invalid_argument", message: "no" },
          { status: 400 },
        ),
      ),
    );

    expect(await readNotifications()).toEqual({ status: "unavailable" });
    expect(await setNotification("chats", false)).toEqual({
      status: "unavailable",
    });
  });
});
