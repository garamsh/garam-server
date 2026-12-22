"use client";

import { Plus } from "lucide-react";
import Link from "next/link";
import { useState, useTransition } from "react";

import type { BotPlugins, PluginCatalogEntry } from "@/features/orgs";
import { putBotPlugins, restartBotWorkspaces } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";

import { pinned } from "../../orgs/[org]/agents/[agent]/_components/bot-plugins";
import { PanelSection } from "./panel-section";

/** A plugin's two-letter mark, where it has no drawing of its own. */
function Mark({ name }: { name: string }) {
  return (
    <span
      aria-hidden
      className="grid size-6 shrink-0 place-items-center rounded-md bg-muted text-xs font-bold text-muted-foreground uppercase"
    >
      {name.slice(0, 2)}
    </span>
  );
}

/**
 * The bot's plugins as switches. Turning one on or off writes the whole
 * list, as the settings screen does; installing, versions and removal
 * are that screen's, which the plus leads to.
 */
export function PanelPlugins({
  org,
  bot,
  initial,
  catalog,
  addHref,
}: {
  org: string;
  bot: string;
  initial: BotPlugins;
  catalog: PluginCatalogEntry[];
  addHref: string;
}) {
  const t = useTranslator();
  const [plugins, setPlugins] = useState(initial);
  const [error, setError] = useState<string | null>(null);
  const [saving, startSaving] = useTransition();
  const [asked, setAsked] = useState(false);
  const declared = new Set(plugins.plugins.map((p) => p.name));
  const baked = catalog.filter((e) => e.baked && !declared.has(e.id));

  function toggle(name: string, enabled: boolean) {
    setError(null);
    startSaving(async () => {
      const result = await putBotPlugins(
        org,
        bot,
        plugins.plugins.map((p) =>
          p.name === name ? { ...pinned(p), enabled } : pinned(p),
        ),
      );
      if (result.status === "error") setError(result.message);
      else setPlugins(result.plugins);
    });
  }

  async function restart() {
    setError(null);
    setAsked(true);
    const result = await restartBotWorkspaces(org, bot);
    if (result.status === "error") {
      setError(result.message);
      setAsked(false);
    }
  }

  return (
    <PanelSection
      title={t("botProfile.plugins")}
      action={
        <Button
          asChild
          variant="ghost"
          size="icon-xs"
          className="max-sm:size-11"
        >
          <Link href={addHref} aria-label={t("botProfile.addPlugin")}>
            <Plus aria-hidden />
          </Link>
        </Button>
      }
    >
      {baked.length === 0 && plugins.plugins.length === 0 ? (
        <p className="text-muted-foreground">{t("botPlugins.none")}</p>
      ) : (
        <ul>
          {baked.map((entry) => (
            <li
              key={entry.id}
              className="flex min-h-8 items-center gap-2.5 max-sm:min-h-11"
            >
              <Mark name={entry.id} />
              <span className="min-w-0 flex-1 truncate">{entry.id}</span>
              <span className="text-xs text-muted-foreground">
                {t("botPlugins.included")}
              </span>
            </li>
          ))}
          {plugins.plugins.map((plugin) => (
            <li key={plugin.name}>
              <label className="flex min-h-8 cursor-pointer items-center gap-2.5 max-sm:min-h-11">
                <Mark name={plugin.name} />
                <span className="min-w-0 flex-1 truncate">{plugin.name}</span>
                <input
                  type="checkbox"
                  role="switch"
                  className="peer sr-only"
                  aria-label={`${t("botPlugins.enabled")}: ${plugin.name}`}
                  checked={plugin.enabled}
                  disabled={saving}
                  onChange={(event) =>
                    toggle(plugin.name, event.target.checked)
                  }
                />
                <span
                  aria-hidden
                  className="relative h-4.5 w-7.5 shrink-0 rounded-full bg-input peer-checked:bg-brand peer-focus-visible:ring-3 peer-focus-visible:ring-ring/50 peer-disabled:opacity-50 after:absolute after:top-0.5 after:left-0.5 after:size-3.5 after:rounded-full after:bg-background after:shadow-xs after:transition-[left] peer-checked:after:left-3.5"
                />
              </label>
            </li>
          ))}
        </ul>
      )}
      {plugins.restartRequired && (
        <div className="mt-1.5 flex flex-wrap items-center gap-2">
          <p role="status" className="text-xs text-muted-foreground">
            {t(asked ? "botPlugins.restartAsked" : "botProfile.restartNeeded")}
          </p>
          {!asked && (
            <Button
              size="sm"
              variant="outline"
              className="max-sm:h-11"
              onClick={restart}
            >
              {t("botPlugins.restartNow")}
            </Button>
          )}
        </div>
      )}
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
    </PanelSection>
  );
}
