import { screen, within } from "@testing-library/react";
import { http } from "msw";
import { describe, expect, it, vi } from "vitest";

import PlacesPage from "@/app/console/orgs/[org]/places/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import { API_URL, fieldBot } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/places",
  useRouter: () => ({ refresh: () => {} }),
}));

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

// Radix Select measures with ResizeObserver, which jsdom lacks.
vi.stubGlobal(
  "ResizeObserver",
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

function renderPlaces() {
  return renderServerComponent(
    PlacesPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve({}),
    }),
    { wrapper: TooltipProvider },
  );
}

describe("the places list's apps", () => {
  it("lists an app instance with one state, and no PC", async () => {
    await renderPlaces();

    const places = screen.getByRole("table", { name: "Places" });
    expect(
      within(places).getByRole("link", { name: fieldBot.name }),
    ).toHaveAttribute(
      "href",
      "/console/orgs/acme/apps/garam-bot-connector/i-1a2b3c",
    );
    expect(places).not.toHaveTextContent("PC");
  });

  it("says an app instance list was refused, and counts no places", async () => {
    server.use(
      http.get(
        `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances`,
        () => problem(403, "permission_denied", "no"),
      ),
    );

    await renderPlaces();

    expect(
      screen.getByText("You can't view this organization's app places"),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 1, name: /Places/ }),
    ).toHaveTextContent(/^Places$/);
  });
});
