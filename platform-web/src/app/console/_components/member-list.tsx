"use client";

import { MoreHorizontal } from "lucide-react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useId, useState } from "react";

import { DataTable, type ColumnDef } from "@/components/data-table";
import { MemberMark } from "@/components/member-mark";
import { StatusDot, type StatusTone } from "@/components/status-dot";
import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { Label } from "@garam/design/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@garam/design/ui/select";
import {
  addMembersToTeam,
  type AddMembersToTeamState,
} from "@/features/orgs/actions";
import type { Translate } from "@/lib/messages";
import { useAddressItem } from "@/hooks/use-address";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "./action-dialog";
import {
  BotProfilePanel,
  PlaceTag,
  useBotProfile,
  type BotProfile,
} from "./bot-profile";
import { ChoiceField, type Choice } from "./choice-field";
import { InactiveButton } from "./inactive-button";
import { RunBotsDialog, type Run } from "./run-bots-dialog";
import { whom } from "./whom";

/** One agent as the list shows it, decided on the server. */
export type MemberRow = {
  kind: "agent";
  grn: string;
  identifier: string;
  name: string;
  href: string;
  /** The agent's one derived state. */
  status: { tone: StatusTone; label: string; working?: boolean };
  /** What holds it, keyed for the filter. */
  runsOn: { key: string; label: string } | null;
  /** The settings a declared bot's row menu leads to. */
  declaredSettingsHref?: string;
  /** On a cluster's bot: whether stopping and starting it is denied. */
  run?: "denied" | "offered";
  /** Present on a bot the table opens a profile for instead of a page. */
  profile?: BotProfile;
};

/**
 * The filters as the URL holds them, and what each can be set to.
 */
export type AgentFilters = {
  team: string;
  runs: string;
  teams: Choice[];
  runsOn: Choice[];
};

/** The filter value meaning "no filter", since an option cannot be "". */
const ANY = "any";

function RowActions({
  row,
  addToTeam,
}: {
  row: MemberRow;
  addToTeam: (rows: MemberRow[]) => void;
}) {
  const t = useTranslator();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="max-sm:size-11"
          aria-label={t("console.memberList.actionsFor", { name: row.name })}
        >
          <MoreHorizontal aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {!row.profile && (
          <DropdownMenuItem asChild>
            <Link href={row.href}>{t("console.memberList.open")}</Link>
          </DropdownMenuItem>
        )}
        {row.declaredSettingsHref && (
          <DropdownMenuItem asChild>
            <Link href={row.declaredSettingsHref}>
              {t("botProfile.settings")}
            </Link>
          </DropdownMenuItem>
        )}
        <DropdownMenuItem onSelect={() => addToTeam([row])}>
          {t("console.memberList.addToGroupItem")}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function columns(
  addToTeam: (rows: MemberRow[]) => void,
  openProfile: (row: MemberRow, from: HTMLElement) => void,
  profileOpen: string | null,
  t: Translate,
): ColumnDef<MemberRow, unknown>[] {
  const name: ColumnDef<MemberRow, unknown> = {
    id: "member",
    header: t("console.memberList.columnName"),
    // The identifier is searched too: names repeat and it does not.
    accessorFn: (row) => `${row.name} ${row.identifier}`,
    meta: { className: "w-[28%]" },
    cell: ({ row: { original: row } }) => (
      <div className="flex min-w-0 flex-col gap-1">
        <div className="flex max-w-90 min-w-0 items-center gap-2.5">
          <MemberMark
            kind={row.kind}
            grn={row.grn}
            name={row.name}
            look={row.profile?.look}
            size={28}
          />
          {/* An identifier is on its owner's own page; the search still
          matches it. */}
          {row.profile ? (
            // The row's one stop that opens its profile; the pointer may
            // use the whole name.
            <a
              href={`?bot=${encodeURIComponent(row.identifier)}`}
              data-bot-opener={row.grn}
              aria-expanded={profileOpen === row.grn}
              onClick={(event) => {
                if (event.metaKey || event.ctrlKey || event.shiftKey) return;
                event.preventDefault();
                openProfile(row, event.currentTarget);
              }}
              className="min-w-0 truncate rounded-sm text-left font-medium underline-offset-4 outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50 max-sm:inline-flex max-sm:min-h-11 max-sm:items-center"
            >
              {row.name}
            </a>
          ) : (
            <Link
              href={row.href}
              className="min-w-0 truncate font-medium underline-offset-4 hover:underline focus-visible:underline max-sm:inline-flex max-sm:min-h-11 max-sm:items-center"
            >
              {row.name}
            </Link>
          )}
        </div>
        {/* Where the status and place columns are not drawn, they stand
          under the name, so one row says all three. */}
        {row.profile && (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 pb-1 pl-[38px] sm:hidden">
            <StatusDot {...row.status} />
            <PlaceTag place={row.profile.place} name={row.profile.placeName} />
          </div>
        )}
      </div>
    ),
  };
  const status: ColumnDef<MemberRow, unknown> = {
    id: "status",
    header: t("console.memberList.columnStatus"),
    accessorFn: (row) => row.status.label,
    meta: { className: "max-sm:hidden" },
    cell: ({ row: { original: row } }) => <StatusDot {...row.status} />,
  };
  const runs: ColumnDef<MemberRow, unknown> = {
    id: "runs",
    header: t("console.memberList.columnRunsOn"),
    accessorFn: (row) => row.runsOn?.label ?? "",
    meta: { className: "max-sm:hidden" },
    cell: ({ row: { original: row } }) =>
      row.profile ? (
        <PlaceTag place={row.profile.place} name={row.profile.placeName} />
      ) : row.runsOn ? (
        row.runsOn.label
      ) : (
        <span className="text-muted-foreground">—</span>
      ),
  };
  const actions: ColumnDef<MemberRow, unknown> = {
    id: "actions",
    header: () => (
      <span className="sr-only">{t("console.memberList.actions")}</span>
    ),
    enableSorting: false,
    // No wider than its button, which stands at the table's end.
    meta: { className: "w-12 text-right" },
    cell: ({ row: { original: row } }) => (
      <RowActions row={row} addToTeam={addToTeam} />
    ),
  };
  return [name, status, runs, actions];
}

function MemberFields({ rows }: { rows: readonly MemberRow[] }) {
  return rows.map((row) => (
    <input key={row.grn} type="hidden" name="member" value={row.grn} />
  ));
}

/** Each member a bulk write could not take, by name, with the reason. */
function Refused({
  rows,
  refused,
}: {
  rows: readonly MemberRow[];
  refused: { member: string; message: string }[];
}) {
  const t = useTranslator();
  if (refused.length === 0) return null;
  return (
    <ul role="alert" className="flex flex-col gap-1 text-danger">
      {refused.map((entry) => (
        <li key={entry.member}>
          {rows.find((row) => row.grn === entry.member)?.name ??
            t("console.memberList.aMember")}
          : {entry.message}
        </li>
      ))}
    </ul>
  );
}

/**
 * Stops the chosen bots, or starts them again. It is asked of those on a
 * cluster; the dialog names the rest with why they are left.
 */
function RunButton({
  act,
  selected,
  onRun,
}: {
  act: Run["act"];
  selected: readonly MemberRow[];
  onRun: (run: Run) => void;
}) {
  const t = useTranslator();
  const offered = selected.filter((row) => row.run === "offered");
  if (offered.length === 0) {
    return (
      <InactiveButton
        reason={t(
          selected.some((row) => row.run === "denied")
            ? "agentPage.run.deniedAll"
            : "agentPage.run.noneOnCluster",
        )}
      >
        {t(`agentPage.run.${act}`)}
      </InactiveButton>
    );
  }
  const run: Run = {
    act,
    bots: offered.map((row) => ({ id: row.identifier, name: row.name })),
    left: selected
      .filter((row) => row.run !== "offered")
      .map((row) => ({
        id: row.identifier,
        name: row.name,
        reason: t(
          row.run === "denied"
            ? "agentPage.run.denied"
            : "agentPage.run.notOnCluster",
        ),
      })),
  };
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      onClick={() => onRun(run)}
    >
      {t(`agentPage.run.${act}Item`)}
    </Button>
  );
}

/**
 * The organization's agents as a table (ADR-0116), with filters kept in
 * the URL so a filtered list can be shared, and the writes that act on
 * them: adding them to a team, for the rows chosen or from one row's
 * menu, and stopping a cluster's bots and starting them again, for the
 * rows chosen.
 */
export function MemberList({
  org,
  rows,
  filters,
  teamChoices,
  empty,
}: {
  org: string;
  rows: MemberRow[];
  filters: AgentFilters;
  /** The teams the server does not deny the caller adding to. */
  teamChoices: Choice[];
  empty: React.ReactNode;
}) {
  const t = useTranslator();
  const router = useRouter();
  const pathname = usePathname();
  // The rows the team dialog is open for; null while it is closed.
  const [adding, setAdding] = useState<MemberRow[] | null>(null);
  // The bots the stop and start dialog is open for.
  const [running, setRunning] = useState<Run | null>(null);
  // `?bot=` names the bot whose profile is open, by its identifier.
  const address = useAddressItem("bot");
  const panel = useBotProfile({
    grn: rows.find((row) => row.identifier === address.value)?.grn ?? null,
    show: (grn) => {
      const row = rows.find((one) => one.grn === grn);
      if (row) address.open(row.identifier);
    },
    hide: address.close,
  });
  // The open profile is read from the rows now listed, so one that left
  // the list, or another organization's, closes itself.
  const opened = rows.find((row) => row.grn === panel.grn)?.profile;

  function setFilter(name: "team" | "runs", value: string) {
    const next = new URLSearchParams();
    const current = { team: filters.team, runs: filters.runs };
    for (const [key, held] of Object.entries({ ...current, [name]: value })) {
      if (held && held !== ANY) next.set(key, held);
    }
    const query = next.toString();
    // A filter adds no step to go back through.
    router.replace(query ? `${pathname}?${query}` : pathname);
  }

  const bulk = (selected: MemberRow[], clear: () => void) => {
    const open = () => {
      setAdding(selected);
      clear();
    };
    return (
      <>
        {teamChoices.length === 0 ? (
          <InactiveButton reason={t("console.memberList.noGroupToAdd")}>
            {t("console.memberList.addToGroup")}
          </InactiveButton>
        ) : (
          <Button type="button" variant="outline" size="sm" onClick={open}>
            {t("console.memberList.addToGroup")}
          </Button>
        )}
        {(["stop", "start"] as const).map((act) => (
          <RunButton
            key={act}
            act={act}
            selected={selected}
            onRun={(run) => {
              setRunning(run);
              clear();
            }}
          />
        ))}
      </>
    );
  };

  const target = adding ?? [];
  // A list with nothing in it and no filter set has nothing to narrow.
  const filtered = filters.team !== "" || filters.runs !== "";
  const nothing = rows.length === 0 && !filtered;

  return (
    <div className="flex items-start gap-6">
      <div className="flex min-w-0 flex-1 flex-col gap-4">
        <DataTable
          label={t("console.memberList.tableBots")}

          columns={columns(
            setAdding,
            (row, from) => panel.open(row.grn, from),
            opened ? panel.grn : null,
            t,
          )}
          isOpen={(row) => opened !== undefined && row.grn === panel.grn}
          data={rows}
          getRowId={(row) => row.grn}
          empty={empty}
          filters={
            nothing ? undefined : (
              <>
                {/* An organization with no group has none to narrow to. */}
                {(filters.teams.length > 0 || filters.team !== "") && (
                  <FilterSelect
                    label={t("console.memberList.group")}
                    value={filters.team}
                    choices={filters.teams}
                    onChange={(value) => setFilter("team", value)}
                  />
                )}
                {filters.runsOn.length > 0 && (
                  <FilterSelect
                    label={t("console.memberList.columnRunsOn")}
                    value={filters.runs}
                    choices={filters.runsOn}
                    onChange={(value) => setFilter("runs", value)}
                  />
                )}
              </>
            )
          }
          search={
            nothing
              ? undefined
              : { placeholder: t("console.memberList.search") }
          }
          selection={{
            name: (row) => t("console.memberList.select", { name: row.name }),
            enabled: () => true,
            actions: bulk,
          }}
        />
        <ActionDialog<AddMembersToTeamState>
          open={adding !== null}
          onOpenChange={(open) => !open && setAdding(null)}
          title={t("console.memberList.addToGroupTitle", {
            who: whom(target, t),
          })}
          description={<p>{t("console.memberList.addToGroupBody")}</p>}
          action={addMembersToTeam}
          initialState={{ status: "idle" }}
          fields={{ org }}
          confirmLabel={t("console.memberList.addToGroup")}
          pendingLabel={t("console.membership.adding")}
          done={(state) =>
            state.status === "done" && state.refused.length === 0
          }
          outcome={(state) =>
            state.status === "done"
              ? state.added === 1
                ? t("console.memberList.addedOne")
                : t("console.memberList.addedMany", { count: state.added })
              : null
          }
        >
          {(state) => (
            <>
              <ChoiceField
                name="group"
                label={t("console.memberList.group")}
                placeholder={t("console.memberList.chooseA", { name: "team" })}
                choices={teamChoices}
              />
              <MemberFields rows={target} />
              {state.status === "done" && (
                <Refused rows={target} refused={state.refused} />
              )}
            </>
          )}
        </ActionDialog>
        <RunBotsDialog org={org} run={running} onChange={setRunning} />
      </div>
      {opened && (
        <BotProfilePanel
          key={opened.grn}
          profile={opened}
          onClose={panel.close}
        />
      )}
    </div>
  );
}

function FilterSelect({
  label,
  value,
  choices,
  onChange,
}: {
  label: string;
  value: string;
  choices: Choice[];
  onChange: (value: string) => void;
}) {
  const t = useTranslator();
  const id = useId();
  return (
    <div className="flex items-center gap-2">
      <Label htmlFor={id} className="text-muted-foreground">
        {label}
      </Label>
      <Select value={value || ANY} onValueChange={onChange}>
        <SelectTrigger id={id} size="sm" className="min-w-36">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ANY}>{t("console.memberList.any")}</SelectItem>
          {choices.map((choice) => (
            <SelectItem key={choice.value} value={choice.value}>
              {choice.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}
