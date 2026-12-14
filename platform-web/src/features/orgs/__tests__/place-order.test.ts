import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { placeOrder } from "@/features/orgs/api/store-writes";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
const redirected = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({
  redirect: (to: string) => {
    redirected(to);
    throw new Error("NEXT_REDIRECT");
  },
}));

function form(files: string[]): FormData {
  const data = new FormData();
  data.set("product", "translate");
  data.set("title", "Contract");
  data.set("request", "Translate it");
  data.set("as", "me");
  for (const id of files) data.append("file", id);
  return data;
}

function recordOrders() {
  const posted: unknown[] = [];
  server.use(
    http.post(
      `${API_URL}/store/products/translate/orders`,
      async ({ request }) => {
        posted.push(await request.json());
        return HttpResponse.json({ id: "o1" }, { status: 201 });
      },
    ),
  );
  return posted;
}

describe("placeOrder", () => {
  it("names the documents the upload route kept, by identifier", async () => {
    const posted = recordOrders();

    await expect(
      placeOrder({ status: "idle" }, form(["f1", "f2"])),
    ).rejects.toThrow("NEXT_REDIRECT");

    expect(posted).toEqual([
      expect.objectContaining({ files: ["f1", "f2"], for: "me" }),
    ]);
    expect(redirected).toHaveBeenCalledWith("/console/store/orders/o1");
  });

  it("refuses more than ten documents before the platform is asked", async () => {
    const posted = recordOrders();
    const ids = Array.from({ length: 11 }, (_, i) => `f${i}`);

    const state = await placeOrder({ status: "idle" }, form(ids));

    expect(state.status).toBe("error");
    expect(posted).toEqual([]);
  });

  it("says a limit as the order's own and not as too many requests", async () => {
    server.use(
      http.post(`${API_URL}/store/products/translate/orders`, () =>
        HttpResponse.json(
          {
            kind: "resource_exhausted",
            message: "the maker takes no more orders",
          },
          { status: 429 },
        ),
      ),
    );

    const state = await placeOrder({ status: "idle" }, form([]));

    expect(state).toEqual({
      status: "error",
      message: expect.stringContaining("the maker takes no more orders"),
    });
  });
});
