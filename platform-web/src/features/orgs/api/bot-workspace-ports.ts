"use server";

import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetchAuthenticated,
  parserFor,
  refusal,
} from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath } from "./orgs";

/** A guest port open for preview, with its address where garam serves one. */
export type BotWorkspacePort = components["schemas"]["BotWorkspacePort"];

/**
 * What a call on a bot's workspace answered where it was refused: the
 * refusal's sentence, and what the ports screen words itself. The
 * client of the platform reads every 503 as garam unreachable, so a
 * bot whose cluster holds no live channel (`bot_not_connected`) is
 * `unreachable` here too; `preview_unconfigured` is the 409 of a garam
 * that serves no preview.
 */
export type PortRefusal = {
  status: "error";
  message: string;
  reason?: "unreachable" | "preview_unconfigured";
};

/** What a read of a workspace's open ports answered. */
export type BotWorkspacePortsResult =
  { status: "ok"; ports: BotWorkspacePort[] } | PortRefusal;

/** What opening or closing a port answered. */
export type BotWorkspacePortWriteResult = { status: "done" } | PortRefusal;

/** What asking for a port's preview answered: the address to open once. */
export type BotWorkspacePortPreviewResult =
  { status: "ok"; url: string } | PortRefusal;

const PortParser = parserFor<BotWorkspacePort>()(
  z.object({ port: z.number().int(), url: z.string().optional() }),
);

const PortsParser = parserFor<components["schemas"]["BotWorkspacePorts"]>()(
  z.object({ ports: z.array(PortParser) }),
);

const PreviewParser = parserFor<
  components["schemas"]["BotWorkspacePortPreview"]
>()(z.object({ url: z.string() }));

const WorkspaceSchema = z.object({
  org: z.string().min(1),
  bot: z.string().min(1),
  workspace: z.string().regex(/^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$/),
});

const PortSchema = z.number().int().min(1).max(65535);

/** The path of a bot's workspace's ports below the API. */
function portsPath(org: string, bot: string, workspace: string): string {
  return `/orgs/${orgPath(org)}/bots/${encodeURIComponent(bot)}/workspaces/${encodeURIComponent(workspace)}/ports`;
}

/** A refusal, with the reason the ports screen words itself. */
function portRefusal(error: unknown): PortRefusal {
  const answer: PortRefusal = refusal(error);
  if (error instanceof GaramUnreachableError) {
    answer.reason = "unreachable";
  } else if (
    error instanceof GaramApiError &&
    error.reason?.code === "preview_unconfigured"
  ) {
    answer.reason = "preview_unconfigured";
  }
  return answer;
}

const NAME_THE_WORKSPACE: PortRefusal = {
  status: "error",
  message: "Name one of the bot's workspaces.",
};

const NAME_THE_PORT: PortRefusal = {
  status: "error",
  message: "A port is a number from 1 to 65535.",
};

/**
 * The guest ports open in a bot's workspace, lowest first (garam root
 * ADR-0343), as its node answers them through its cluster's live
 * channel.
 */
export async function listBotWorkspacePorts(
  org: string,
  bot: string,
  workspace: string,
): Promise<BotWorkspacePortsResult> {
  if (!WorkspaceSchema.safeParse({ org, bot, workspace }).success) {
    return NAME_THE_WORKSPACE;
  }
  try {
    const answer = await garamFetchAuthenticated(
      portsPath(org, bot, workspace),
      PortsParser,
    );
    return { status: "ok", ports: answer.ports };
  } catch (error) {
    return portRefusal(error);
  }
}

/** Opens a guest port of a bot's workspace for preview. */
export async function openBotWorkspacePort(
  org: string,
  bot: string,
  workspace: string,
  port: number,
): Promise<BotWorkspacePortWriteResult> {
  if (!WorkspaceSchema.safeParse({ org, bot, workspace }).success) {
    return NAME_THE_WORKSPACE;
  }
  if (!PortSchema.safeParse(port).success) return NAME_THE_PORT;
  try {
    await garamFetchAuthenticated(
      `${portsPath(org, bot, workspace)}/${port}`,
      PortParser,
      { method: "PUT" },
    );
    return { status: "done" };
  } catch (error) {
    return portRefusal(error);
  }
}

/** Closes a guest port of a bot's workspace. */
export async function closeBotWorkspacePort(
  org: string,
  bot: string,
  workspace: string,
  port: number,
): Promise<BotWorkspacePortWriteResult> {
  if (!WorkspaceSchema.safeParse({ org, bot, workspace }).success) {
    return NAME_THE_WORKSPACE;
  }
  if (!PortSchema.safeParse(port).success) return NAME_THE_PORT;
  try {
    await garamFetchAuthenticated(
      `${portsPath(org, bot, workspace)}/${port}`,
      z.unknown(),
      { method: "DELETE" },
    );
    return { status: "done" };
  } catch (error) {
    return portRefusal(error);
  }
}

/**
 * The address that opens a port's preview and starts the caller's own
 * session there, good once and for a minute: it is opened at once and
 * kept nowhere.
 */
export async function openBotWorkspacePortPreview(
  org: string,
  bot: string,
  workspace: string,
  port: number,
): Promise<BotWorkspacePortPreviewResult> {
  if (!WorkspaceSchema.safeParse({ org, bot, workspace }).success) {
    return NAME_THE_WORKSPACE;
  }
  if (!PortSchema.safeParse(port).success) return NAME_THE_PORT;
  try {
    const answer = await garamFetchAuthenticated(
      `${portsPath(org, bot, workspace)}/${port}/preview`,
      PreviewParser,
      { method: "POST" },
    );
    return { status: "ok", url: answer.url };
  } catch (error) {
    return portRefusal(error);
  }
}
