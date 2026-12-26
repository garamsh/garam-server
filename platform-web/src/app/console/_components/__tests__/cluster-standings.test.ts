import { describe, expect, it, vi } from "vitest";

import type { ChatBot } from "@/features/orgs";
import { translator } from "@/lib/messages";

import { clusterStandings } from "../bot-states";

const lookupBotPlaces = vi.hoisted(() => vi.fn());
vi.mock("@/features/orgs", () => ({ lookupBotPlaces }));

const grn = (id: string) => `grn:acme/iam/bot/decl-${id}`;
const bot = (id: string, availability?: ChatBot["availability"]): ChatBot => ({
  grn: grn(id),
  name: id,
  namespace: "bots",
  instance: "grn:acme/apps/instance/one",
  instanceName: "one",
  availability,
});

describe("how a list's cluster bots stand", () => {
  it("is online or at work only for a running one, and says why for the rest", async () => {
    lookupBotPlaces.mockResolvedValue({ status: "refused" });
    const on = { status: "True", reason: "Ready" } as const;
    const standings = await clusterStandings(
      "acme",
      [
        bot("idle", on),
        bot("busy", on),
        bot("stopped", { status: "False", reason: "Stopped" }),
        bot("silent", { status: "Unknown", reason: "NotReported" }),
        bot("unjudged"),
      ],
      new Map([
        [grn("busy"), "working"],
        // Presence does not turn a stopped bot's mark on.
        [grn("stopped"), "working"],
      ]),
      translator("en"),
    );
    expect(Object.fromEntries(standings)).toEqual({
      [grn("idle")]: { status: "online", label: "On" },
      [grn("busy")]: { status: "working", label: "Working" },
      [grn("stopped")]: { status: "offline", label: "Stopped" },
      [grn("silent")]: { status: "offline", label: "No report yet" },
      [grn("unjudged")]: { status: "offline", label: "Not checked" },
    });
  });
});
