import { screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import AgentPage from "@/app/console/orgs/[org]/agents/[agent]/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import { API_URL, reportedAgent } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

let language = "en";
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => language }));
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

const digest = `sha256:${"a".repeat(64)}`;

/** The bot's plugins: the display plugin on or off, and where it is applied. */
function display(enabled: boolean, state: string) {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/plugins`, () =>
      HttpResponse.json({ plugins: [] }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/bot-model-usage`, () =>
      HttpResponse.json({ period: "2026-12", models: [] }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/bots/1c3d5e7f90a2b4c6/plugins`, () =>
      HttpResponse.json({
        plugins: [
          {
            name: "display",
            ref: `registry.garam.sh/mica/plugins/display@${digest}`,
            repository: "registry.garam.sh/mica/plugins/display",
            version: "1.0.0",
            enabled,
            states: [{ attachment: "main", state }],
          },
        ],
        restartRequired: false,
        pluginsSupported: true,
      }),
    ),
  );
}

/** The bot online, or reporting nothing. */
function online(on: boolean) {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/presence`, () =>
      HttpResponse.json({
        entries: on
          ? [
              {
                who: reportedAgent.grn,
                status: "online",
                seenAt: "2026-12-19T00:00:00Z",
              },
            ]
          : [],
      }),
    ),
  );
}

function renderAgent() {
  return renderServerComponent(
    AgentPage({
      params: Promise.resolve({ org: "acme", agent: "1c3d5e7f90a2b4c6" }),
    }),
    { wrapper: TooltipProvider },
  );
}

describe("agent page screen tab (garam#2995)", () => {
  it("offers the screen where the display plugin is on and the bot is running", async () => {
    display(true, "Applied");
    online(true);
    await renderAgent();
    expect(screen.getByRole("tab", { name: "Screen" })).toBeInTheDocument();
  });

  it("names it in Korean for a Korean reader", async () => {
    language = "ko";
    display(true, "Applied");
    online(true);
    await renderAgent();
    language = "en";
    expect(screen.getByRole("tab", { name: "화면" })).toBeInTheDocument();
  });

  it("offers no screen where the display plugin is off", async () => {
    display(false, "Disabled");
    online(true);
    await renderAgent();
    expect(screen.queryByRole("tab", { name: "Screen" })).toBeNull();
  });

  it("offers no screen where the plugin is not applied yet", async () => {
    display(true, "Pulling");
    online(true);
    await renderAgent();
    expect(screen.queryByRole("tab", { name: "Screen" })).toBeNull();
  });

  it("offers no screen to a bot that is not running", async () => {
    display(true, "Applied");
    online(false);
    await renderAgent();
    expect(screen.queryByRole("tab", { name: "Screen" })).toBeNull();
  });
});
