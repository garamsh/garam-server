"use client";

import { Banner } from "@garam/design/components/banner";
import { Button } from "@garam/design/ui/button";
import type { BotDeclaration, DeclaredTool } from "@/features/orgs";
import {
  removeBotTool,
  type RemoveBotToolState,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../../_components/action-dialog";

const idle: RemoveBotToolState = { status: "idle" };

/**
 * The outside servers and Secret keys a declared bot reaches: each tool
 * its permissions name, with its server's host and the Secret it takes,
 * and the Secrets no tool takes. A tool can be removed here; garam's own
 * cannot. Nothing where the bot declares neither.
 */
export function BotTools({
  org,
  bot,
  declaration,
}: {
  org: string;
  bot: string;
  declaration: BotDeclaration;
}) {
  const t = useTranslator();
  const tools = declaration.tools ?? [];
  const secrets = declaration.secrets ?? [];
  if (tools.length === 0 && secrets.length === 0) return null;
  const loose = secrets.filter((s) => !tools.some((tool) => tool.secret === s));

  return (
    <section
      aria-labelledby="bot-tools-title"
      className="flex max-w-3xl flex-col gap-3"
    >
      <h3 id="bot-tools-title" className="font-medium">
        {t("orgBots.toolsTitle")}
      </h3>
      {secrets.length > 0 && (
        <p className="text-muted-foreground">{t("orgBots.toolsSecretStays")}</p>
      )}
      <ul className="flex flex-col divide-y rounded-md border">
        {tools.map((tool) => (
          <li
            key={tool.name}
            className="flex flex-wrap items-center justify-between gap-2 p-3"
          >
            <ToolFacts tool={tool} />
            {!tool.builtin && (
              <RemoveTool
                org={org}
                bot={bot}
                declaration={declaration}
                tool={tool}
              />
            )}
          </li>
        ))}
        {loose.map((secret) => (
          <li key={secret} className="p-3 wrap-anywhere">
            {t("orgBots.toolsSecret", { name: secret })}
          </li>
        ))}
      </ul>
    </section>
  );
}

function ToolFacts({ tool }: { tool: DeclaredTool }) {
  const t = useTranslator();
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <span className="font-medium wrap-anywhere">
        {tool.builtin ? t("orgBots.toolsBuiltin") : tool.name}
      </span>
      {tool.server && (
        <details>
          <summary className="cursor-pointer rounded-md text-muted-foreground outline-none select-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50">
            {hostOf(tool.server)}
          </summary>
          <p className="mt-1 wrap-anywhere">{tool.server}</p>
        </details>
      )}
      {tool.secret && (
        <span className="text-muted-foreground wrap-anywhere">
          {t("orgBots.toolsSecret", { name: tool.secret })}
        </span>
      )}
    </div>
  );
}

/** The server's host, or the address as written where it is no URL. */
function hostOf(server: string): string {
  return URL.canParse(server) ? new URL(server).host : server;
}

function RemoveTool({
  org,
  bot,
  declaration,
  tool,
}: {
  org: string;
  bot: string;
  declaration: BotDeclaration;
  tool: DeclaredTool;
}) {
  const t = useTranslator();
  const { installation, instance, generation } = declaration;
  const alone =
    tool.secret !== undefined &&
    !declaration.tools?.some(
      (other) => other.name !== tool.name && other.secret === tool.secret,
    );
  return (
    <ActionDialog<RemoveBotToolState>
      trigger={
        <Button
          size="sm"
          variant="ghost"
          aria-label={t("orgBots.toolsRemoveNamed", { name: tool.name })}
        >
          {t("orgBots.toolsRemove")}
        </Button>
      }
      title={t("orgBots.toolsRemoveTitle", { name: tool.name })}
      description={
        <>
          <p>{t("orgBots.toolsRestart")}</p>
          {alone && (
            <p className="wrap-anywhere">
              {t("orgBots.toolsSecretToo", { name: tool.secret! })}
            </p>
          )}
        </>
      }
      action={removeBotTool}
      initialState={idle}
      fields={{
        org,
        bot,
        installation,
        instance,
        generation,
        tool: tool.name,
      }}
      confirmLabel={t("orgBots.toolsRemove")}
      pendingLabel={t("orgBots.toolsRemoving")}
      destructive
      done={(state) => state.status === "removed"}
    >
      {(state) =>
        state.status === "conflict" && (
          <div role="alert" className="flex flex-col items-start gap-2">
            <Banner tone="warn" title={t("orgBots.editConflict")} />
            <Button asChild variant="outline">
              <a href={`/console/orgs/${org}/agents/${bot}?tab=settings`}>
                {t("orgBots.editReload")}
              </a>
            </Button>
          </div>
        )
      }
    </ActionDialog>
  );
}
