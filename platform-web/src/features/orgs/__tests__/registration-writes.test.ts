import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import {
  approveBotRegistration,
  endBotRegistration,
} from "@/features/orgs/api/registration-writes";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));

function form(values: Record<string, string>): FormData {
  const data = new FormData();
  data.set("org", "acme");
  for (const [key, value] of Object.entries(values)) data.set(key, value);
  return data;
}

const idle = { status: "idle" } as const;

describe("approveBotRegistration", () => {
  it("names the SOUL version the administrator read", async () => {
    const sent: unknown[] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/registered-bots/rex/approval`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json({});
        },
      ),
    );

    const state = await approveBotRegistration(
      idle,
      form({ bot: "rex", soulVersion: "3" }),
    );

    expect(state).toEqual({ status: "done" });
    expect(sent).toEqual([{ soulVersion: 3 }]);
  });

  it("says the refusal when the SOUL was revised since it was read", async () => {
    server.use(
      http.post(`${API_URL}/v1/orgs/acme/registered-bots/rex/approval`, () =>
        HttpResponse.json(
          { code: "conflict", message: "The SOUL was revised." },
          { status: 409 },
        ),
      ),
    );

    const state = await approveBotRegistration(
      idle,
      form({ bot: "rex", soulVersion: "2" }),
    );

    expect(state.status).toBe("error");
  });

  it("sends nothing without a SOUL version", async () => {
    const state = await approveBotRegistration(idle, form({ bot: "rex" }));

    expect(state).toEqual({
      status: "error",
      message: "Name the bot and the SOUL read.",
    });
  });
});

describe("endBotRegistration", () => {
  it("deletes the registration it names", async () => {
    const ended: string[] = [];
    server.use(
      http.delete(
        `${API_URL}/v1/orgs/acme/registered-bots/:bot`,
        ({ params }) => {
          ended.push(String(params.bot));
          return new HttpResponse(null, { status: 204 });
        },
      ),
    );

    const state = await endBotRegistration(idle, form({ bot: "rex" }));

    expect(state).toEqual({ status: "done" });
    expect(ended).toEqual(["rex"]);
  });
});

describe("a refusal the action words itself", () => {
  it("is in the language the request asks for", async () => {
    language.value = "ko";
    try {
      const state = await endBotRegistration(idle, form({ bot: "" }));
      expect(state).toEqual({
        status: "error",
        message: "종료할 등록을 지정하세요.",
      });
    } finally {
      language.value = "en";
    }
  });
});
