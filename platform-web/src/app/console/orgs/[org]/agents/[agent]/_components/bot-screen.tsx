"use client";

import { useEffect, useRef, useState } from "react";

import { Button } from "@garam/design/ui/button";
import {
  listBotWorkspacePorts,
  openBotWorkspacePort,
  openBotWorkspacePortPreview,
  type PortRefusal,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

/** The port the display plugin's websockify listens on (garamsh/mvmd#1100). */
export const SCREEN_PORT = 6080;

type RFBClient = import("@novnc/novnc").default;

type Phase = "idle" | "connecting" | "watching" | "operating";

/**
 * A bot's screen (garam#2995, mvmd ADR 0122): the display plugin's VNC,
 * drawn by noVNC over the websockify port's preview address. Who may
 * see it and who may operate it are the preview's own (garam root
 * ADR-0343): garam answers the address only to a member allowed to read
 * the bot, and the preview host ends the socket where that lapses. It
 * opens to watch; "Operate" lets the keyboard and mouse in.
 */
export function BotScreen({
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
  const [phase, setPhase] = useState<Phase>("idle");
  const [error, setError] = useState<string | null>(null);
  const stage = useRef<HTMLDivElement>(null);
  const client = useRef<RFBClient | null>(null);

  // Set once the person has left: what was asked before then answers into
  // a page that is gone, and sets nothing.
  const left = useRef(false);

  // The socket ends with the view, whichever way the person leaves. It
  // closes a moment later, and a client no longer held says nothing here.
  useEffect(() => {
    left.current = false;
    return () => {
      left.current = true;
      const held = client.current;
      client.current = null;
      held?.disconnect();
    };
  }, []);

  function refused(result: PortRefusal) {
    if (result.reason === "unreachable") {
      setError(t("botScreen.unreachable"));
    } else if (result.reason === "preview_unconfigured") {
      setError(t("botScreen.unconfigured"));
    } else {
      setError(result.message);
    }
    setPhase("idle");
  }

  async function show() {
    setError(null);
    setPhase("connecting");
    // The screen's port is opened when it is not, as the ports tab does.
    const ports = await listBotWorkspacePorts(org, bot, workspace);
    if (left.current) return;
    if (ports.status === "error") return refused(ports);
    if (!ports.ports.some((p) => p.port === SCREEN_PORT)) {
      const opened = await openBotWorkspacePort(
        org,
        bot,
        workspace,
        SCREEN_PORT,
      );
      if (left.current) return;
      if (opened.status === "error") return refused(opened);
    }
    const preview = await openBotWorkspacePortPreview(
      org,
      bot,
      workspace,
      SCREEN_PORT,
    );
    if (left.current) return;
    if (preview.status === "error") return refused(preview);

    // The one-time address starts the person's session at the preview
    // host; the socket then carries its cookie.
    const address = new URL(preview.url);
    try {
      await fetch(address, { mode: "no-cors", credentials: "include" });
    } catch {
      if (left.current) return;
      setError(t("botScreen.refused"));
      setPhase("idle");
      return;
    }
    const socket = new URL("/websockify", address);
    socket.protocol = address.protocol === "http:" ? "ws:" : "wss:";

    const { default: RFB } = await import("@novnc/novnc");
    const target = stage.current;
    if (left.current || target === null) return;
    let rfb: RFBClient;
    try {
      rfb = new RFB(target, socket.href);
    } catch {
      setError(t("botScreen.refused"));
      setPhase("idle");
      return;
    }
    rfb.viewOnly = true;
    rfb.scaleViewport = true;
    client.current = rfb;
    rfb.addEventListener("connect", () => {
      if (client.current === rfb) setPhase("watching");
    });
    rfb.addEventListener("disconnect", (event) => {
      if (client.current !== rfb) return;
      client.current = null;
      setPhase((was) => {
        // Ended before it was up: the preview host refused the socket.
        if (was === "connecting") setError(t("botScreen.refused"));
        else if (!(event as CustomEvent).detail?.clean) {
          setError(t("botScreen.lost"));
        }
        return "idle";
      });
    });
  }

  function operate() {
    if (client.current === null) return;
    client.current.viewOnly = false;
    client.current.focus();
    setPhase("operating");
  }

  function watch() {
    if (client.current === null) return;
    client.current.viewOnly = true;
    setPhase("watching");
  }

  function stop() {
    client.current?.disconnect();
  }

  const live = phase === "watching" || phase === "operating";

  return (
    <div className="flex max-w-5xl flex-col gap-4">
      <p className="text-muted-foreground">{t("botScreen.description")}</p>
      <div className="flex flex-wrap items-end gap-2">
        {workspaces.length > 1 && (
          <label className="flex flex-col gap-1">
            <span>{t("botScreen.workspace")}</span>
            <select
              className="h-9 rounded-md border bg-background px-2"
              value={workspace}
              disabled={phase !== "idle"}
              onChange={(event) => setWorkspace(event.target.value)}
            >
              {workspaces.map((name) => (
                <option key={name} value={name}>
                  {name}
                </option>
              ))}
            </select>
          </label>
        )}
        {!live && (
          <Button disabled={phase !== "idle"} onClick={() => void show()}>
            {t("botScreen.show")}
          </Button>
        )}
        {live && phase === "watching" && (
          <Button onClick={operate}>{t("botScreen.operate")}</Button>
        )}
        {live && phase === "operating" && (
          <Button variant="outline" onClick={watch}>
            {t("botScreen.watch")}
          </Button>
        )}
        {live && (
          <Button variant="ghost" onClick={stop}>
            {t("botScreen.stop")}
          </Button>
        )}
      </div>
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      <div
        ref={stage}
        aria-label={t("botScreen.screen")}
        className={
          live ? "aspect-video w-full rounded-md border bg-black" : "hidden"
        }
      />
    </div>
  );
}
