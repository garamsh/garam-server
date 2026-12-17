import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { setProductLimits } from "@/features/orgs/api/product-writes";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

function form(fields: Record<string, string>): FormData {
  const data = new FormData();
  for (const [name, value] of Object.entries(fields)) data.set(name, value);
  return data;
}

describe("setProductLimits", () => {
  it("sends a limit left empty as no limit", async () => {
    let body: unknown;
    server.use(
      http.put(
        `${API_URL}/v1/orgs/acme/product-limits`,
        async ({ request }) => {
          body = await request.json();
          return HttpResponse.json({
            received: 0,
            botMinutes: 0,
            since: "2026-12-01T00:00:00Z",
            until: "2027-01-01T00:00:00Z",
          });
        },
      ),
    );

    const state = await setProductLimits(
      { status: "idle" },
      form({
        org: "acme",
        ordersPerMonth: "50",
        ordersPerPersonPerDay: " ",
        botHoursPerMonth: "8",
      }),
    );

    expect(state).toEqual({ status: "done" });
    expect(body).toEqual({ ordersPerMonth: 50, botHoursPerMonth: 8 });
  });

  it.each(["0", "1000001", "2.5", "many"])(
    "refuses %s before asking the server",
    async (value) => {
      const state = await setProductLimits(
        { status: "idle" },
        form({
          org: "acme",
          ordersPerMonth: "",
          ordersPerPersonPerDay: "",
          botHoursPerMonth: value,
        }),
      );

      expect(state.status).toBe("error");
    },
  );
});
