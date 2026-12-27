import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { BotTools } from "@/app/console/orgs/[org]/agents/[agent]/_components/bot-tools";
import { readDeclarationOn, type BotDeclaration } from "@/features/orgs";
import { removeBotTool } from "@/features/orgs/actions";
import {
  API_URL,
  botConnectorInstallation,
  fieldBot,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const BOT = "1c3d5e7f90a2b4c6";
const INSTANCE = "i-1a2b3c";
const DECLARATION = `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances/${INSTANCE}/declarations/${BOT}`;

const search = {
  name: "search",
  server: "https://search.example.com/mcp",
  secretRef: "search/token",
  note: "kept",
};
const docs = {
  name: "docs",
  server: "https://docs.example.com:8443/v1/mcp",
  secretRef: "search/token",
};

/** A Bot whose permissions are `permissions`, at generation 3. */
function serve(permissions: unknown) {
  const sent: { object: { spec: Record<string, unknown> } }[] = [];
  const stored = {
    id: BOT,
    instance: `grn:acme/iam/instance/${INSTANCE}`,
    generation: 3,
    object: {
      apiVersion: "bot.garam.sh/v1alpha1",
      kind: "Bot",
      metadata: { namespace: "org-acme", name: "g10" },
      spec: { persona: { role: "Answers" }, permissions, newer: { a: 1 } },
    },
    createdAt: "2026-12-17T00:00:00Z",
    updatedAt: "2026-12-17T00:00:00Z",
  };
  server.use(
    http.get(DECLARATION, () => HttpResponse.json(stored)),
    http.put(DECLARATION, async ({ request }) => {
      sent.push((await request.json()) as (typeof sent)[number]);
      return HttpResponse.json({ ...stored, generation: 4 });
    }),
  );
  return sent;
}

function remove(tool: string, generation = 3) {
  const form = new FormData();
  for (const [name, value] of Object.entries({
    org: "acme",
    bot: BOT,
    installation: "garam-bot-connector",
    instance: INSTANCE,
    generation: String(generation),
    tool,
  }))
    form.set(name, value);
  return removeBotTool({ status: "idle" }, form);
}

const rest = { persona: { role: "Answers" }, newer: { a: 1 } };

describe("removing a declared bot's tool", () => {
  it("keeps a secret another tool takes, and every other member", async () => {
    const sent = serve({
      tools: [search, docs],
      secrets: ["search/token", "loose/key"],
      egress: [{ host: "api.example.com" }],
    });

    expect(await remove("docs")).toEqual({ status: "removed" });
    expect(sent.map((s) => s.object.spec)).toEqual([
      {
        ...rest,
        permissions: {
          tools: [search],
          secrets: ["search/token", "loose/key"],
          egress: [{ host: "api.example.com" }],
        },
      },
    ]);
  });

  it("removes the secret only that tool took", async () => {
    const sent = serve({
      tools: [search, { name: "hub" }],
      secrets: ["search/token", "loose/key"],
    });

    await remove("search");

    expect(sent[0]!.object.spec.permissions).toEqual({
      tools: [{ name: "hub" }],
      secrets: ["loose/key"],
    });
  });

  it("leaves no empty member behind the last tool", async () => {
    const sent = serve({ tools: [search], secrets: ["search/token"] });

    await remove("search");

    expect(sent[0]!.object.spec).toEqual(rest);
  });

  it("does not remove garam's own tool", async () => {
    const sent = serve({ tools: [{ name: "hub" }, search] });

    expect(await remove("hub")).toEqual({ status: "invalid" });
    expect(sent).toEqual([]);
    expect(await remove("search")).toEqual({ status: "removed" });
  });

  it("writes nothing over a change made since it was read", async () => {
    const sent = serve({ tools: [search], secrets: ["search/token"] });

    expect(await remove("search", 2)).toEqual({ status: "conflict" });
    expect(sent).toEqual([]);
    expect(await remove("search", 3)).toEqual({ status: "removed" });
  });
});

const declaration: BotDeclaration = {
  installation: "garam-bot-connector",
  instance: INSTANCE,
  generation: 3,
  tools: [
    {
      name: "search",
      server: "https://search.example.com/mcp",
      secret: "search/token",
    },
    { name: "hub", builtin: true },
  ],
  secrets: ["search/token", "loose/key"],
};

function show(of: BotDeclaration = declaration) {
  return render(<BotTools org="acme" bot={BOT} declaration={of} />);
}

describe("what a declared bot reaches", () => {
  it("is read from its declaration by name", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/installations`, () =>
        HttpResponse.json([{ ...botConnectorInstallation, botHosting: true }]),
      ),
      http.get(
        `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances`,
        () => HttpResponse.json([fieldBot]),
      ),
    );
    serve({
      tools: [search, { name: "hub" }],
      secrets: ["search/token"],
    });

    const read = await readDeclarationOn(
      "acme",
      `grn:acme/iam/instance/${INSTANCE}`,
      BOT,
    );

    expect(read.status === "ok" ? read.data : read).toMatchObject({
      tools: [
        {
          name: "search",
          server: search.server,
          secret: "search/token",
          builtin: false,
        },
        { name: "hub", builtin: true },
      ],
      secrets: ["search/token"],
    });
  });

  it("names each server by its host, each secret, and offers no removal of garam's tool", () => {
    show();

    expect(screen.getByText("search.example.com")).toBeVisible();
    expect(
      screen.getByText("https://search.example.com/mcp"),
    ).not.toBeVisible();
    expect(screen.getByText("Secret: search/token")).toBeVisible();
    expect(screen.getByText("Secret: loose/key")).toBeVisible();
    expect(screen.getByText("garam built-in tools")).toBeVisible();
    expect(
      screen.getAllByRole("button").map((b) => b.getAttribute("aria-label")),
    ).toEqual(["Remove search"]);
  });

  it("is nothing for a bot with neither", () => {
    const { container } = show({
      ...declaration,
      tools: undefined,
      secrets: undefined,
    });

    expect(container).toBeEmptyDOMElement();
  });

  it("asks once, saying the bot restarts, and removes the tool", async () => {
    const sent = serve({ tools: [search], secrets: ["search/token"] });
    show();
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: "Remove search" }));
    const dialog = within(screen.getByRole("alertdialog"));
    expect(dialog.getByText("The bot restarts.")).toBeVisible();
    expect(sent).toEqual([]);
    await user.click(dialog.getByRole("button", { name: "Remove" }));

    await vi.waitFor(() =>
      expect(screen.queryByRole("alertdialog")).toBeNull(),
    );
    expect(sent).toHaveLength(1);
  });
});
