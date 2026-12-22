import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { BotPlugins } from "@/app/console/orgs/[org]/agents/[agent]/_components/bot-plugins";
import type {
  BotPlugins as BotPluginsData,
  PluginCatalogEntry,
} from "@/features/orgs";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

// `revalidatePath` needs a request scope the test does not run in.
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const digest = "sha256:" + "ab".repeat(32);

const catalog: PluginCatalogEntry[] = [
  {
    id: "node",
    repository: "ghcr.io/garamsh/plugins/node",
    source: "garam",
    baked: false,
  },
  {
    id: "go",
    repository: "ghcr.io/garamsh/plugins/go",
    source: "garam",
    baked: false,
  },
  {
    id: "docker",
    repository: "ghcr.io/garamsh/plugins/docker",
    source: "garam",
    baked: true,
  },
];

const nodeOn = {
  name: "node",
  ref: `ghcr.io/garamsh/plugins/node@${digest}`,
  repository: "ghcr.io/garamsh/plugins/node",
  version: "1.1.0",
  enabled: true,
  states: [{ attachment: "main", state: "Applied" }],
};

function declared(over: Partial<BotPluginsData> = {}): BotPluginsData {
  return {
    plugins: [nodeOn],
    restartRequired: false,
    pluginsSupported: true,
    ...over,
  };
}

const goVersions = {
  repository: "ghcr.io/garamsh/plugins/go",
  readAt: "2026-12-17T00:00:00Z",
  stale: false,
  versions: [
    {
      tag: "1.24.0-rc.1",
      digest,
      name: "go",
      version: "1.24.0-rc.1",
      stable: false,
      needsRestart: false,
    },
    {
      tag: "1.23.4",
      digest,
      name: "go",
      version: "1.23.4",
      stable: true,
      needsRestart: false,
      options: { version: { type: "string", default: "1.23" } },
    },
  ],
};

const nodeVersions = {
  repository: "ghcr.io/garamsh/plugins/node",
  readAt: "2026-12-17T00:00:00Z",
  stale: true,
  versions: [
    {
      tag: "1.2.0",
      digest,
      name: "node",
      version: "1.2.0",
      stable: true,
      needsRestart: false,
    },
    {
      tag: "1.1.0",
      digest,
      name: "node",
      version: "1.1.0",
      stable: true,
      needsRestart: false,
    },
  ],
};

/** Answers the routes the section calls, keeping what each PUT sent. */
function registry(answer: () => BotPluginsData) {
  const puts: { plugins: Record<string, unknown>[] }[] = [];
  let restarts = 0;
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/plugin-versions`, ({ request }) => {
      const reference = new URL(request.url).searchParams.get("reference");
      return HttpResponse.json(
        reference?.includes("/go") ? goVersions : nodeVersions,
      );
    }),
    http.put(
      `${API_URL}/v1/orgs/acme/bots/rev/plugins`,
      async ({ request }) => {
        const body = (await request.json()) as {
          plugins: Record<string, unknown>[];
        };
        puts.push(body);
        return HttpResponse.json(answer());
      },
    ),
    http.post(`${API_URL}/v1/orgs/acme/bots/rev/restart`, () => {
      restarts++;
      return new HttpResponse(null, { status: 204 });
    }),
  );
  return { puts, restarts: () => restarts };
}

describe("bot plugins", () => {
  it("says what a plugin is, and that garam's tools are always on", () => {
    render(
      <BotPlugins
        org="acme"
        bot="rev"
        initial={declared()}
        catalog={catalog}
        garamTools
      />,
    );

    expect(screen.getByText(/such as Python or Go/)).toBeInTheDocument();
    expect(
      screen.getByText("garam tools: always on for every bot."),
    ).toBeInTheDocument();
  });

  it("says nothing of garam's tools where the cluster does not give them", () => {
    render(
      <BotPlugins
        org="acme"
        bot="rev"
        initial={declared()}
        catalog={catalog}
        garamTools={false}
      />,
    );

    expect(screen.queryByText(/garam tools/)).not.toBeInTheDocument();
  });

  it("shows a baked plugin as included, with no switch", () => {
    render(
      <BotPlugins
        org="acme"
        bot="rev"
        initial={declared()}
        catalog={catalog}
        garamTools={false}
      />,
    );
    const docker = screen.getByText("docker").closest("li")!;
    expect(within(docker).getByText("Included by default")).toBeInTheDocument();
    expect(within(docker).queryByRole("switch")).not.toBeInTheDocument();
    expect(screen.getByRole("switch", { name: /node/ })).toBeChecked();
    expect(screen.getByText("On")).toBeInTheDocument();
  });

  it("turns installing off where the bot's cluster takes no plugins, saying why", () => {
    render(
      <BotPlugins
        org="acme"
        bot="rev"
        initial={declared({
          pluginsSupported: false,
          pluginsUnsupportedReason:
            "garam cannot tell which release of interface 1 the cluster's definitions carry",
        })}
        catalog={catalog}
        garamTools={false}
      />,
    );
    expect(
      screen.getByRole("button", { name: "Install plugin" }),
    ).toBeDisabled();
    expect(
      screen.getByText(/takes no workspace plugins yet/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/cannot tell which release of interface 1/),
    ).toBeInTheDocument();
  });

  it("installs a plugin at its highest stable version with its options", async () => {
    const { puts } = registry(() =>
      declared({
        plugins: [
          nodeOn,
          {
            name: "go",
            ref: `ghcr.io/garamsh/plugins/go@${digest}`,
            repository: "ghcr.io/garamsh/plugins/go",
            version: "1.23.4",
            enabled: true,
            states: [],
            options: { version: "1.23" },
          },
        ],
      }),
    );
    const user = userEvent.setup();
    render(
      <BotPlugins
        org="acme"
        bot="rev"
        initial={declared()}
        catalog={catalog}
        garamTools={false}
      />,
    );

    await user.click(screen.getByRole("button", { name: "Install plugin" }));
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Plugin" }),
      "ghcr.io/garamsh/plugins/go",
    );
    await user.click(screen.getByRole("button", { name: "Show versions" }));
    expect(
      await screen.findByRole("combobox", { name: "Version" }),
    ).toHaveValue("1.23.4");
    expect(screen.getByRole("textbox", { name: "Option version" })).toHaveValue(
      "1.23",
    );
    await user.click(screen.getByRole("button", { name: "Install" }));

    await waitFor(() => expect(puts).toHaveLength(1));
    expect(puts[0].plugins).toEqual([
      { reference: nodeOn.ref, version: "1.1.0", enabled: true },
      {
        reference: "ghcr.io/garamsh/plugins/go",
        version: "1.23.4",
        options: { version: "1.23" },
        enabled: true,
      },
    ]);
    expect(await screen.findByText("go")).toBeInTheDocument();
  });

  it("changes a plugin's version by its tag and keeps the others pinned", async () => {
    const { puts } = registry(() =>
      declared({ plugins: [{ ...nodeOn, version: "1.2.0", states: [] }] }),
    );
    const user = userEvent.setup();
    render(
      <BotPlugins
        org="acme"
        bot="rev"
        initial={declared()}
        catalog={catalog}
        garamTools={false}
      />,
    );

    await user.click(screen.getByRole("button", { name: "Change version" }));
    const select = await screen.findByRole("combobox", {
      name: "Version: node",
    });
    expect(screen.getByText(/may be out of date/)).toBeInTheDocument();
    await user.selectOptions(select, "1.2.0");
    await user.click(screen.getByRole("button", { name: "Use this version" }));

    await waitFor(() => expect(puts).toHaveLength(1));
    expect(puts[0].plugins).toEqual([
      {
        reference: "ghcr.io/garamsh/plugins/node",
        version: "1.2.0",
        enabled: true,
      },
    ]);
    expect(await screen.findByText("Applying")).toBeInTheDocument();
  });

  it("turns a plugin off", async () => {
    const { puts } = registry(() =>
      declared({ plugins: [{ ...nodeOn, enabled: false }] }),
    );
    const user = userEvent.setup();
    render(
      <BotPlugins
        org="acme"
        bot="rev"
        initial={declared()}
        catalog={catalog}
        garamTools={false}
      />,
    );

    await user.click(screen.getByRole("switch", { name: /node/ }));

    await waitFor(() => expect(puts).toHaveLength(1));
    expect(puts[0].plugins).toEqual([
      { reference: nodeOn.ref, version: "1.1.0", enabled: false },
    ]);
    await waitFor(() =>
      expect(screen.getByRole("switch", { name: /node/ })).not.toBeChecked(),
    );
  });

  it("asks for a restart only on the button, with one request", async () => {
    const calls = registry(() => declared());
    const user = userEvent.setup();
    const waiting = declared({
      plugins: [
        {
          ...nodeOn,
          states: [{ attachment: "main", state: "RestartRequired" }],
        },
      ],
      restartRequired: true,
    });
    render(
      <BotPlugins
        org="acme"
        bot="rev"
        initial={waiting}
        catalog={catalog}
        garamTools
      />,
    );

    expect(screen.getByText(/needs a short restart/)).toBeInTheDocument();
    expect(screen.getByText("Restart needed")).toBeInTheDocument();
    expect(calls.restarts()).toBe(0);
    const button = screen.getByRole("button", { name: "Restart now" });
    await user.dblClick(button);

    expect(await screen.findByText(/Restart asked/)).toBeInTheDocument();
    expect(calls.restarts()).toBe(1);
    expect(
      screen.queryByRole("button", { name: "Restart now" }),
    ).not.toBeInTheDocument();
  });
});
