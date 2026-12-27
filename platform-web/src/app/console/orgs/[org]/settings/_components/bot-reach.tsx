"use client";

import { useState, useTransition } from "react";

import {
  SettingsButton,
  SettingsFailure,
  SettingsGroup,
  SettingsSection,
} from "@garam/design/settings/frame.tsx";
import { useUnsaved } from "@garam/design/settings/unsaved.ts";
import { Textarea } from "@garam/design/ui/textarea";
import { setOrgBotReach } from "@/features/orgs/actions";
import { MAX_BOT_HOSTS, isBotHost, typedHosts } from "@/lib/bot-hosts";
import { useTranslator } from "@/lib/messages/locale-context";
import { orRefusal } from "@/lib/unsent-action";

type Internet = "open" | "listed";

/**
 * Where the organization's bots may go: any public address, or the
 * listed hosts alone (ADR-0442 decision 11). Nothing is saved as it is
 * picked: the change reaches the bots that are there, so how many it
 * holds to the list is said first, and saved by a press.
 */
export function BotReach({
  org,
  internet,
  hosts,
  bots,
}: {
  org: string;
  internet: Internet;
  hosts: string[];
  /** How many bots are on the clusters, or null where not read. */
  bots: number | null;
}) {
  const t = useTranslator();
  const stored = hosts.join("\n");
  const [draft, setDraft] = useState<{ internet: Internet; text: string }>();
  const [failure, setFailure] = useState<string>();
  const [saving, startSaving] = useTransition();
  const shown = draft ?? { internet, text: stored };
  const typed = typedHosts(shown.text);
  const changed =
    draft !== undefined &&
    (draft.internet !== internet ||
      (draft.internet === "listed" && typed.join("\n") !== stored));
  useUnsaved(changed);
  const wrong =
    shown.internet === "listed" ? typed.filter((h) => !isBotHost(h)) : [];
  const tooMany = shown.internet === "listed" && typed.length > MAX_BOT_HOSTS;
  const invalid = wrong.length > 0 || tooMany;

  function change(next: Partial<typeof shown>) {
    setDraft({ ...shown, ...next });
    setFailure(undefined);
  }

  function save() {
    startSaving(async () => {
      const state = await orRefusal(
        setOrgBotReach(
          org,
          shown.internet,
          // Left out under `open`, so the list is kept for the next time.
          shown.internet === "listed" ? typed : undefined,
        ),
      );
      if (state.status === "error") setFailure(state.message);
      else setDraft(undefined);
    });
  }

  return (
    <SettingsSection id="bot-reach" title={t("settings.reach.title")}>
      <SettingsGroup label={t("settings.reach.title")}>
        {(["open", "listed"] as const).map((choice) => (
          <label
            key={choice}
            className="flex min-h-16 items-center gap-3 px-4 py-2"
          >
            <input
              type="radio"
              name="bot-internet"
              className="size-4 accent-foreground"
              checked={shown.internet === choice}
              disabled={saving}
              onChange={() => change({ internet: choice })}
              aria-describedby={`bot-internet-${choice}`}
              aria-label={t(`settings.reach.${choice}`)}
            />
            <span className="min-w-0 flex-1">
              <span className="block text-sm font-semibold">
                {t(`settings.reach.${choice}`)}
              </span>
              <span
                id={`bot-internet-${choice}`}
                className="mt-0.5 block text-xs text-muted-foreground"
              >
                {t(`settings.reach.${choice}Hint`)}
              </span>
            </span>
          </label>
        ))}
        {shown.internet === "listed" && (
          <div className="flex flex-col gap-2 px-4 py-3">
            <label htmlFor="bot-hosts" className="text-sm font-semibold">
              {t("settings.reach.hosts")}
            </label>
            <Textarea
              id="bot-hosts"
              value={shown.text}
              disabled={saving}
              spellCheck={false}
              autoCapitalize="none"
              aria-invalid={invalid || undefined}
              aria-describedby="bot-hosts-note"
              onChange={(event) => change({ text: event.target.value })}
            />
            <p id="bot-hosts-note" className="text-xs text-muted-foreground">
              {t("settings.reach.hostsHint")}
            </p>
            {wrong.length > 0 && (
              <SettingsFailure>
                {t("settings.reach.notHosts", { hosts: wrong.join(", ") })}
              </SettingsFailure>
            )}
            {tooMany && (
              <SettingsFailure>
                {t("settings.reach.tooMany", { max: MAX_BOT_HOSTS })}
              </SettingsFailure>
            )}
          </div>
        )}
        {changed && (
          <div className="flex flex-wrap items-center gap-2 px-4 py-3">
            <p role="status" className="min-w-0 flex-1 basis-40 text-sm">
              {shown.internet === "open"
                ? t("settings.reach.willOpen")
                : bots !== null &&
                  t(
                    bots === 1
                      ? "settings.reach.willHoldOne"
                      : "settings.reach.willHold",
                    { count: bots },
                  )}
            </p>
            <SettingsButton
              variant="default"
              disabled={saving || invalid}
              onClick={save}
            >
              {t("settings.reach.save")}
            </SettingsButton>
            <SettingsButton
              variant="ghost"
              disabled={saving}
              onClick={() => {
                setDraft(undefined);
                setFailure(undefined);
              }}
            >
              {t("settings.reach.cancel")}
            </SettingsButton>
            {failure && <SettingsFailure>{failure}</SettingsFailure>}
          </div>
        )}
      </SettingsGroup>
    </SettingsSection>
  );
}
