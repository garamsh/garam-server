"use client";

import { useState, useTransition } from "react";

import { Banner } from "@garam/design/components/banner";
import { Badge } from "@garam/design/ui/badge";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import {
  putBotPlugins,
  readPluginVersions,
  restartBotWorkspaces,
} from "@/features/orgs/actions";
import type {
  BotPlugin,
  BotPluginWrite,
  BotPlugins as BotPluginsData,
  PluginCatalogEntry,
  PluginVersionList,
} from "@/features/orgs";
import { useTranslator } from "@/lib/messages/locale-context";
import type { MessageKey } from "@/lib/messages";
import { orRefusal } from "@/lib/unsent-action";

/** The states mvmd answers of a plugin (mvmd ADR 0122), in display order. */
const STATES = ["Failed", "RestartRequired", "Pulling", "Applied", "Disabled"];

/**
 * A bot's workspace plugins (garam#3003, garam-bot ADR 0098): install
 * one from the list or by its OCI reference, pick its version, turn it
 * on or off, remove it, and restart the workspaces when a plugin needs
 * it. Every change writes the whole list; garam pins each tag to its
 * digest. A restart happens only on the button.
 */
export function BotPlugins({
  org,
  bot,
  initial,
  catalog,
  garamTools,
}: {
  org: string;
  bot: string;
  initial: BotPluginsData;
  catalog: PluginCatalogEntry[];
  /** Its cluster says it gives every bot the garam tools. */
  garamTools: boolean;
}) {
  const t = useTranslator();
  const [plugins, setPlugins] = useState(initial);
  const [error, setError] = useState<string | null>(null);
  const [saving, startSaving] = useTransition();
  const [restart, setRestart] = useState<"idle" | "asking" | "asked">("idle");
  const [installing, setInstalling] = useState(false);
  // What was just written and not yet reported back.
  const [applying, setApplying] = useState<Set<string>>(new Set());

  const declared = new Set(plugins.plugins.map((p) => p.name));
  const baked = catalog.filter((e) => e.baked && !declared.has(e.id));

  function save(next: BotPluginWrite[], touched: string[]) {
    setError(null);
    startSaving(async () => {
      const result = await orRefusal(putBotPlugins(org, bot, next));
      if (result.status === "error") {
        setError(result.message);
        return;
      }
      setPlugins(result.plugins);
      setApplying(new Set(touched));
      setInstalling(false);
    });
  }

  async function askRestart() {
    if (restart !== "idle") return;
    setRestart("asking");
    setError(null);
    const result = await orRefusal(restartBotWorkspaces(org, bot));
    if (result.status === "error") {
      setError(result.message);
      setRestart("idle");
      return;
    }
    setRestart("asked");
  }

  return (
    <div className="flex max-w-3xl flex-col gap-4">
      <p className="text-muted-foreground">{t("botPlugins.description")}</p>
      {garamTools && <p>{t("botPlugins.garamTools")}</p>}
      {plugins.restartRequired && (
        <Banner
          tone="warn"
          title={t("botPlugins.restartNotice")}
          action={
            restart === "asked" ? undefined : (
              <Button
                size="sm"
                disabled={restart !== "idle"}
                onClick={askRestart}
              >
                {t("botPlugins.restartNow")}
              </Button>
            )
          }
        >
          {restart === "asked" ? t("botPlugins.restartAsked") : null}
        </Banner>
      )}
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      {plugins.plugins.length === 0 && baked.length === 0 ? (
        <p>{t("botPlugins.none")}</p>
      ) : (
        <ul className="flex flex-col divide-y rounded-md border">
          {baked.map((entry) => (
            <li
              key={entry.id}
              className="flex flex-wrap items-center justify-between gap-2 p-3"
            >
              <span className="font-medium">{entry.id}</span>
              <Badge variant="secondary">{t("botPlugins.included")}</Badge>
            </li>
          ))}
          {plugins.plugins.map((plugin) => (
            <PluginRow
              key={plugin.name}
              org={org}
              plugin={plugin}
              applying={applying.has(plugin.name)}
              disabled={saving}
              onToggle={(enabled) =>
                save(
                  writes(plugins.plugins, (p) =>
                    p.name === plugin.name
                      ? { ...pinned(p), enabled }
                      : pinned(p),
                  ),
                  [plugin.name],
                )
              }
              onVersion={(tag) =>
                save(
                  writes(plugins.plugins, (p) =>
                    p.name === plugin.name
                      ? { ...pinned(p), reference: p.repository, version: tag }
                      : pinned(p),
                  ),
                  [plugin.name],
                )
              }
              onRemove={() =>
                save(
                  plugins.plugins
                    .filter((p) => p.name !== plugin.name)
                    .map(pinned),
                  [],
                )
              }
            />
          ))}
        </ul>
      )}
      {!plugins.pluginsSupported && (
        <Banner tone="warn" title={t("botPlugins.unsupported")}>
          {plugins.pluginsUnsupportedReason}
        </Banner>
      )}
      {installing && plugins.pluginsSupported ? (
        <InstallForm
          org={org}
          catalog={catalog.filter((e) => !e.baked && !declared.has(e.id))}
          disabled={saving}
          onCancel={() => setInstalling(false)}
          onInstall={(entry) =>
            save([...plugins.plugins.map(pinned), entry], [])
          }
        />
      ) : (
        <div>
          <Button
            variant="outline"
            disabled={!plugins.pluginsSupported}
            onClick={() => setInstalling(true)}
          >
            {t("botPlugins.install")}
          </Button>
        </div>
      )}
    </div>
  );
}

/** A declared plugin as written back: pinned by its digest. */
function pinned(p: BotPlugin): BotPluginWrite {
  return {
    reference: p.ref,
    version: p.version,
    options: p.options,
    enabled: p.enabled,
  };
}

function writes(
  plugins: BotPlugin[],
  each: (p: BotPlugin) => BotPluginWrite,
): BotPluginWrite[] {
  return plugins.map(each);
}

/** The one state a row shows: the worst the workspaces report. */
function stateKey(
  plugin: BotPlugin,
  applying: boolean,
): { key: MessageKey; reason?: string } {
  const reported = STATES.find((s) =>
    plugin.states.some((st) => st.state === s),
  );
  const wanted = plugin.enabled ? "Applied" : "Disabled";
  if (applying && reported !== wanted && reported !== "Failed") {
    return { key: "botPlugins.state.applying" };
  }
  if (reported === undefined) {
    return {
      key: plugin.enabled
        ? "botPlugins.state.applying"
        : "botPlugins.state.Disabled",
    };
  }
  if (reported === "Failed") {
    const failed = plugin.states.find((st) => st.state === "Failed");
    const reason = failed?.message || failed?.reason;
    return reason
      ? { key: "botPlugins.state.failedBecause", reason }
      : { key: "botPlugins.state.Failed" };
  }
  return { key: `botPlugins.state.${reported}` as MessageKey };
}

function PluginRow({
  org,
  plugin,
  applying,
  disabled,
  onToggle,
  onVersion,
  onRemove,
}: {
  org: string;
  plugin: BotPlugin;
  applying: boolean;
  disabled: boolean;
  onToggle: (enabled: boolean) => void;
  onVersion: (tag: string) => void;
  onRemove: () => void;
}) {
  const t = useTranslator();
  const [versions, setVersions] = useState<PluginVersionList | null>(null);
  const [tag, setTag] = useState(plugin.version);
  const [error, setError] = useState<string | null>(null);
  const state = stateKey(plugin, applying);

  async function loadVersions() {
    setError(null);
    const result = await readPluginVersions(org, plugin.repository);
    if (result.status === "error") {
      setError(result.message);
      return;
    }
    setVersions(result.versions);
  }

  return (
    <li className="flex flex-col gap-2 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="font-medium">{plugin.name}</span>
          <span className="text-muted-foreground">{plugin.version}</span>
          <Badge
            variant={
              state.key.startsWith("botPlugins.state.failed") ||
              state.key === "botPlugins.state.Failed"
                ? "destructive"
                : "outline"
            }
          >
            {t(state.key, { reason: state.reason ?? "" })}
          </Badge>
        </div>
        <div className="flex items-center gap-2">
          <label className="flex items-center gap-1">
            <input
              type="checkbox"
              role="switch"
              aria-label={`${t("botPlugins.enabled")}: ${plugin.name}`}
              checked={plugin.enabled}
              disabled={disabled}
              onChange={(event) => onToggle(event.target.checked)}
            />
          </label>
          <Button
            size="sm"
            variant="outline"
            disabled={disabled}
            onClick={loadVersions}
          >
            {t("botPlugins.changeVersion")}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            disabled={disabled}
            onClick={onRemove}
          >
            {t("botPlugins.remove")}
          </Button>
        </div>
      </div>
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      {versions && (
        <div className="flex flex-wrap items-center gap-2">
          <VersionSelect
            label={`${t("botPlugins.version")}: ${plugin.name}`}
            versions={versions}
            value={tag}
            onChange={setTag}
          />
          <Button
            size="sm"
            disabled={disabled || tag === plugin.version}
            onClick={() => onVersion(tag)}
          >
            {t("botPlugins.saveVersion")}
          </Button>
        </div>
      )}
    </li>
  );
}

function VersionSelect({
  label,
  versions,
  value,
  onChange,
}: {
  label: string;
  versions: PluginVersionList;
  value: string;
  onChange: (tag: string) => void;
}) {
  const t = useTranslator();
  return (
    <>
      <select
        aria-label={label}
        className="h-8 rounded-md border bg-background px-2"
        value={value}
        onChange={(event) => onChange(event.target.value)}
      >
        {versions.versions.map((v) => (
          <option key={v.tag} value={v.tag}>
            {v.tag}
          </option>
        ))}
      </select>
      {versions.stale && (
        <span className="text-muted-foreground">{t("botPlugins.stale")}</span>
      )}
    </>
  );
}

/** The highest stable tag, or the newest where none is stable. */
function defaultTag(list: PluginVersionList): string {
  return (list.versions.find((v) => v.stable) ?? list.versions[0])?.tag ?? "";
}

/** An option's default as devcontainer-feature.json writes it. */
function optionDefault(schema: unknown): string {
  if (schema && typeof schema === "object" && "default" in schema) {
    const value = (schema as { default: unknown }).default;
    return value === undefined || value === null ? "" : String(value);
  }
  return "";
}

function InstallForm({
  org,
  catalog,
  disabled,
  onCancel,
  onInstall,
}: {
  org: string;
  catalog: PluginCatalogEntry[];
  disabled: boolean;
  onCancel: () => void;
  onInstall: (entry: BotPluginWrite) => void;
}) {
  const t = useTranslator();
  const [chosen, setChosen] = useState("");
  const [typed, setTyped] = useState("");
  const [versions, setVersions] = useState<PluginVersionList | null>(null);
  const [tag, setTag] = useState("");
  const [options, setOptions] = useState<Record<string, string>>({});
  const [error, setError] = useState<string | null>(null);
  const reference = typed.trim() || chosen;
  const version = versions?.versions.find((v) => v.tag === tag);

  async function loadVersions() {
    setError(null);
    setVersions(null);
    const result = await readPluginVersions(org, reference);
    if (result.status === "error") {
      setError(result.message);
      return;
    }
    const first = defaultTag(result.versions);
    setVersions(result.versions);
    setTag(first);
    setOptions(defaultsOf(result.versions, first));
  }

  function defaultsOf(list: PluginVersionList, of: string) {
    const schema = list.versions.find((v) => v.tag === of)?.options ?? {};
    return Object.fromEntries(
      Object.entries(schema).map(([name, s]) => [name, optionDefault(s)]),
    );
  }

  return (
    <div className="flex flex-col gap-3 rounded-md border p-3">
      <p className="font-medium">{t("botPlugins.installTitle")}</p>
      <label className="flex flex-col gap-1">
        <span>{t("botPlugins.choose")}</span>
        <select
          className="h-8 rounded-md border bg-background px-2"
          value={chosen}
          onChange={(event) => {
            setChosen(event.target.value);
            setVersions(null);
          }}
        >
          <option value="">{t("botPlugins.choosePlaceholder")}</option>
          {catalog.map((entry) => (
            <option key={entry.repository} value={entry.repository}>
              {entry.id}
            </option>
          ))}
        </select>
      </label>
      <label className="flex flex-col gap-1">
        <span>{t("botPlugins.reference")}</span>
        <Input
          value={typed}
          placeholder={t("botPlugins.referenceHint")}
          onChange={(event) => {
            setTyped(event.target.value);
            setVersions(null);
          }}
        />
      </label>
      <div>
        <Button
          size="sm"
          variant="outline"
          disabled={reference === ""}
          onClick={loadVersions}
        >
          {t("botPlugins.loadVersions")}
        </Button>
      </div>
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      {versions && (
        <>
          <div className="flex flex-wrap items-center gap-2">
            <VersionSelect
              label={t("botPlugins.version")}
              versions={versions}
              value={tag}
              onChange={(next) => {
                setTag(next);
                setOptions(defaultsOf(versions, next));
              }}
            />
          </div>
          {Object.keys(version?.options ?? {}).map((name) => (
            <label key={name} className="flex flex-col gap-1">
              <span>{t("botPlugins.option", { name })}</span>
              <Input
                value={options[name] ?? ""}
                onChange={(event) =>
                  setOptions({ ...options, [name]: event.target.value })
                }
              />
            </label>
          ))}
          <div className="flex gap-2">
            <Button
              size="sm"
              disabled={disabled || tag === ""}
              onClick={() =>
                onInstall({
                  reference: versions.repository,
                  version: tag,
                  options:
                    Object.keys(options).length > 0 ? options : undefined,
                  enabled: true,
                })
              }
            >
              {t("botPlugins.save")}
            </Button>
            <Button size="sm" variant="ghost" onClick={onCancel}>
              {t("botPlugins.cancel")}
            </Button>
          </div>
        </>
      )}
    </div>
  );
}
