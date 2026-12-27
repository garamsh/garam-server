"use client";

import { useEffect, useState, useTransition } from "react";

import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import {
  closeBotWorkspacePort,
  listBotWorkspacePorts,
  openBotWorkspacePort,
  openBotWorkspacePortPreview,
  type BotWorkspacePort,
  type PortRefusal,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";
import { orRefusal } from "@/lib/unsent-action";

/**
 * A bot's workspace ports (garam#3010, garam root ADR-0343): the ports
 * open for preview in one of its workspaces, each with its preview
 * address; opening and closing one; and opening its preview, which
 * asks garam for an address that starts the person's own session at
 * the preview's host and opens it in a new tab at once. The workspaces
 * offered are those the bot's cluster reported; another is typed.
 */
export function BotPorts({
  org,
  bot,
  workspaces,
}: {
  org: string;
  bot: string;
  workspaces: string[];
}) {
  const t = useTranslator();
  const [workspace, setWorkspace] = useState(workspaces[0] ?? "");
  const [shown, setShown] = useState<string | null>(null);
  const [ports, setPorts] = useState<BotWorkspacePort[] | null>(null);
  const [port, setPort] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, startBusy] = useTransition();

  function refused(result: PortRefusal) {
    if (result.reason === "unreachable") {
      setError(t("botPorts.unreachable"));
    } else if (result.reason === "preview_unconfigured") {
      setError(t("botPorts.unconfigured"));
    } else {
      setError(result.message);
    }
  }

  async function load(name: string) {
    const result = await orRefusal(listBotWorkspacePorts(org, bot, name));
    if (result.status === "error") {
      setPorts(null);
      refused(result);
      return;
    }
    setShown(name);
    setPorts(result.ports);
  }

  function show(name: string) {
    setError(null);
    startBusy(() => load(name));
  }

  // The one workspace the cluster reported is shown without asking.
  useEffect(() => {
    if (workspaces.length === 1) startBusy(() => load(workspaces[0]));
    // Only on the first render: a later choice is the person's.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  function open() {
    if (shown === null) return;
    const number = Number(port);
    setError(null);
    startBusy(async () => {
      const result = await orRefusal(
        openBotWorkspacePort(org, bot, shown, number),
      );
      if (result.status === "error") {
        refused(result);
        return;
      }
      setPort("");
      await load(shown);
    });
  }

  function close(number: number) {
    if (shown === null) return;
    setError(null);
    startBusy(async () => {
      const result = await orRefusal(
        closeBotWorkspacePort(org, bot, shown, number),
      );
      if (result.status === "error") {
        refused(result);
        return;
      }
      await load(shown);
    });
  }

  async function preview(number: number) {
    if (shown === null) return;
    setError(null);
    // Opened on the press itself, so no popup blocker stops it, and
    // sent to the address once garam answers it.
    const tab = window.open("", "_blank");
    if (tab) tab.opener = null;
    const result = await orRefusal(
      openBotWorkspacePortPreview(org, bot, shown, number),
    );
    if (result.status === "error") {
      tab?.close();
      refused(result);
      return;
    }
    if (tab) {
      tab.location.href = result.url;
    } else {
      window.location.assign(result.url);
    }
  }

  return (
    <div className="flex max-w-3xl flex-col gap-4">
      <p className="text-muted-foreground">{t("botPorts.description")}</p>
      <div className="flex flex-wrap items-end gap-2">
        <label className="flex flex-col gap-1">
          <span>{t("botPorts.workspace")}</span>
          {workspaces.length > 0 ? (
            <select
              className="h-9 rounded-md border bg-background px-2"
              value={workspace}
              onChange={(event) => setWorkspace(event.target.value)}
            >
              {workspaces.map((name) => (
                <option key={name} value={name}>
                  {name}
                </option>
              ))}
            </select>
          ) : (
            <Input
              value={workspace}
              placeholder={t("botPorts.workspaceHint")}
              onChange={(event) => setWorkspace(event.target.value.trim())}
            />
          )}
        </label>
        <Button
          variant="outline"
          disabled={busy || workspace === ""}
          onClick={() => show(workspace)}
        >
          {t("botPorts.show")}
        </Button>
      </div>
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      {ports !== null && shown !== null && (
        <>
          {ports.length === 0 ? (
            <p>{t("botPorts.none")}</p>
          ) : (
            <ul className="flex flex-col divide-y rounded-md border">
              {ports.map((p) => (
                <li
                  key={p.port}
                  className="flex flex-wrap items-center justify-between gap-2 p-3"
                >
                  <div className="flex flex-col">
                    <span className="font-medium">{p.port}</span>
                    <span className="wrap-anywhere text-muted-foreground">
                      {p.url ?? t("botPorts.noAddress")}
                    </span>
                  </div>
                  <div className="flex items-center gap-2">
                    {p.url !== undefined && (
                      <Button
                        size="sm"
                        disabled={busy}
                        onClick={() => preview(p.port)}
                      >
                        {t("botPorts.preview")}
                      </Button>
                    )}
                    <Button
                      size="sm"
                      variant="ghost"
                      disabled={busy}
                      onClick={() => close(p.port)}
                    >
                      {t("botPorts.close")}
                    </Button>
                  </div>
                </li>
              ))}
            </ul>
          )}
          <form
            className="flex flex-wrap items-end gap-2"
            onSubmit={(event) => {
              event.preventDefault();
              open();
            }}
          >
            <label className="flex flex-col gap-1">
              <span>{t("botPorts.port")}</span>
              <Input
                type="number"
                min={1}
                max={65535}
                inputMode="numeric"
                value={port}
                onChange={(event) => setPort(event.target.value)}
              />
            </label>
            <Button type="submit" disabled={busy || port === ""}>
              {t("botPorts.open")}
            </Button>
          </form>
        </>
      )}
    </div>
  );
}
