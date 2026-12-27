import { screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import AgentPage from "@/app/console/orgs/[org]/agents/[agent]/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "ko" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", async () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/agents/1c3d5e7f90a2b4c6",
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

describe("bot status card", () => {
  it("words how long the state has held in the reader's language, the time inside the sentence (ADR-0256)", async () => {
    await renderServerComponent(
      AgentPage({
        params: Promise.resolve({ org: "acme", agent: "1c3d5e7f90a2b4c6" }),
      }),
      { wrapper: TooltipProvider },
    );

    const status = screen.getByRole("region", { name: "상태" });
    expect(status).toHaveTextContent(/.+부터 — \d+ (day|days)/);
    expect(status).not.toHaveTextContent("Since");
  });
});
