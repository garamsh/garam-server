"use client";

import { useState, useTransition } from "react";

import { AccessSettings } from "@garam/design/settings/access.tsx";
import { SettingsButton } from "@garam/design/settings/frame.tsx";
import { useTranslator } from "@/lib/messages/locale-context";
import { orElse } from "@/lib/unsent-action";

import type { Entry, Side, SideName } from "./entry";
import { readOlder } from "./read-older";

const time = (entry: Entry) => Date.parse(entry.at);

/** The oldest time a side has been read to. */
const reach = (side: Side) =>
  side.entries.reduce(
    (oldest, entry) => Math.min(oldest, time(entry)),
    Infinity,
  );

/**
 * The access log: the openings of registered bots, and under them the
 * policy service's records and the organization's events mixed by time.
 * Rows are shown only back to where every list with more has been read,
 * so reading further back never puts one between rows already shown.
 */
export function AccessScreen({
  org,
  openings,
  openingsFailure,
  records,
  events,
}: {
  org: string;
  openings?: readonly Entry[];
  openingsFailure?: string;
  records: Side;
  events: Side;
}) {
  const t = useTranslator();
  const [sides, setSides] = useState({ records, events });
  const [withChecks, setWithChecks] = useState(false);
  const [busy, start] = useTransition();

  const names = ["records", "events"] as const;
  const open = names.filter((name) => sides[name].next !== undefined);
  const cutoff = Math.max(-Infinity, ...open.map((name) => reach(sides[name])));
  const all = names
    .flatMap((name) => sides[name].entries)
    .filter((entry) => time(entry) >= cutoff)
    .sort((a, b) => time(b) - time(a));
  const checks = all.filter((entry) => entry.appCheck).length;
  const shown = withChecks ? all : all.filter((entry) => !entry.appCheck);
  const failure = names.flatMap((name) => sides[name].failure ?? []).join(" ");
  // A list that was not read at all has no rows to show.
  const unread = names.every(
    (name) => sides[name].failure && sides[name].entries.length === 0,
  );

  function older() {
    const behind: SideName[] = open.filter(
      (name) => reach(sides[name]) >= cutoff,
    );
    start(async () => {
      const read = await orElse(
        Promise.all(
          behind.map(async (name) => {
            const page = await readOlder(org, name, sides[name].next as string);
            return [name, page] as const;
          }),
        ),
        null,
      );
      // Left as it stands, for the reader to ask again.
      if (!read) return;
      setSides((held) => {
        const next = { ...held };
        for (const [name, page] of read) {
          next[name] = {
            entries: [...held[name].entries, ...page.entries],
            next: page.next,
            failure: page.failure,
          };
        }
        return next;
      });
    });
  }

  return (
    <div className="flex flex-col gap-3">
      <AccessSettings
        openings={openings}
        openingsFailure={openingsFailure}
        records={unread ? undefined : shown}
        recordsFailure={failure || undefined}
        older={open.length > 0 ? older : undefined}
        busy={busy}
      />
      {checks > 0 && (
        <div className="mx-auto w-full max-w-220">
          <SettingsButton
            variant="ghost"
            onClick={() => setWithChecks((on) => !on)}
          >
            {withChecks
              ? t("audit.hideApps")
              : t("audit.showApps", { count: checks })}
          </SettingsButton>
        </div>
      )}
    </div>
  );
}
