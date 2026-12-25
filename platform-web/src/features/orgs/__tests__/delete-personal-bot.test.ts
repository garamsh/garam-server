import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { deletePersonalBot } from "@/features/orgs/api/delete-personal-bot";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: vi.fn() }));

/** Deletes `pb-1`, garam answering `status`; what was asked, and said. */
async function remove(status: number, pc?: string) {
  const asked: string[] = [];
  server.use(
    http.delete(`${API_URL}/v1/me/bots/:bot`, ({ request }) => {
      const url = new URL(request.url);
      asked.push(url.pathname + url.search);
      return status === 204
        ? new HttpResponse(null, { status })
        : HttpResponse.json(
            { error: { code: "bot.other_pc", message: "Another PC." } },
            { status },
          );
    }),
  );
  const form = new FormData();
  form.set("bot", "pb-1");
  if (pc) form.set("pc", pc);
  const answer = await deletePersonalBot({ status: "idle" }, form);
  return { asked, answer };
}

describe("deleting one of the person's own bots", () => {
  it("names the bot and the PC its record names", async () => {
    expect(await remove(204, "pc 1")).toEqual({
      asked: ["/v1/me/bots/pb-1?pc=pc+1"],
      answer: { status: "done" },
    });
  });

  it("names no PC for a record that names none", async () => {
    expect((await remove(204)).asked).toEqual(["/v1/me/bots/pb-1"]);
  });

  it("takes a record garam no longer holds as deleted", async () => {
    expect((await remove(404)).answer).toEqual({ status: "done" });
  });

  it("says a refusal", async () => {
    expect((await remove(409, "pc")).answer).toMatchObject({ status: "error" });
  });
});
