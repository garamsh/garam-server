"use client";

import { MoreHorizontal } from "lucide-react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useId, useState } from "react";

import { DataTable, type ColumnDef } from "@/components/data-table";
import { MemberMark } from "@/components/member-mark";
import { StatusDot, type StatusTone } from "@/components/status-dot";
import { Time } from "@/components/time";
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
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "./action-dialog";
import {
  BotProfilePanel,
  PlaceTag,
  useBotProfile,
  type BotProfile,
} from "./bot-profile";
import { InactiveButton } from "./inactive-button";

/** One person or agent as the list shows it, decided on the server. */
export type MemberRow = {
  kind: "person" | "agent";
  grn: string;
  identifier: string;
  name: string;
  href: string;
  /** A person's role, or an agent's one derived state. */
  status: { tone: StatusTone; label: string };
  /** What makes an agent's state so; none for a person. */
  detail: string | null;
  /** What holds an agent, keyed for the filter; none for a person. */
  runsOn: { key: string; label: string } | null;
  /** When an agent last reported; none for a person or before any. */
  lastSeen: string | null;
  /** Present on a bot the table opens a profile for instead of a page. */
  profile?: BotProfile;
};

/** A value a filter or a dialog offers, and how it is named. */
export type Choice = { value: string; label: string };

/**
 * The filters as the URL holds them, and what each can be set to.
 * `runsOn` is null on the people list, which has no such filter.
 */
export type MemberFilters = {
  team: string;
  runs: string;
  teams: Choice[];
  runsOn: Choice[] | null;
};

/** The filter value meaning "no filter", since an option cannot be "". */
const ANY = "any";

function columns(
  kind: MemberRow["kind"],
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
    cell: ({ row: { original: row } }) => (
      <div className="flex min-w-0 items-center gap-2.5">
        <MemberMark kind={row.kind} name={row.name} />
        {/* An identifier is on its owner's own page; the search still
            matches it. */}
        {row.profile ? (
          // The row's one stop that opens its profile; the pointer may
          // use the whole name.
          <button
            type="button"
            data-bot-opener={row.grn}
            aria-expanded={profileOpen === row.grn}
            onClick={(event) => openProfile(row, event.currentTarget)}
            className="min-w-0 rounded-sm text-left font-medium wrap-anywhere underline-offset-4 outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50"
          >
            {row.name}
          </button>
        ) : (
          <Link
            href={row.href}
            className="min-w-0 font-medium wrap-anywhere underline-offset-4 hover:underline focus-visible:underline"
          >
            {row.name}
          </Link>
        )}
      </div>
    ),
  };
  const status: ColumnDef<MemberRow, unknown> = {
    id: "status",
    header:
      kind === "person"
        ? t("console.memberList.columnRole")
        : t("console.memberList.columnStatus"),
    accessorFn: (row) => row.status.label,
    cell: ({ row: { original: row } }) => (
      <div className="flex flex-col gap-0.5">
        <StatusDot {...row.status} />
        {row.detail && (
          <span className="text-xs text-muted-foreground">{row.detail}</span>
        )}
      </div>
    ),
  };
  const agentColumns: ColumnDef<MemberRow, unknown>[] = [
    {
      id: "runs",
      header: t("console.memberList.columnRunsOn"),
      accessorFn: (row) => row.runsOn?.label ?? "",
      cell: ({ row: { original: row } }) =>
        row.profile ? (
          <span className="flex flex-col items-start gap-1">
            <PlaceTag place={row.profile.place} />
            {/* A cluster is told by name too; a PC is its owner's. */}
            {row.profile.place === "cluster" && row.runsOn && (
              <span className="text-xs text-muted-foreground">
                {row.runsOn.label}
              </span>
            )}
          </span>
        ) : row.runsOn ? (
          row.runsOn.label
        ) : (
          <span className="text-muted-foreground">—</span>
        ),
    },
    {
      id: "seen",
      header: t("console.memberList.columnLastReport"),
      accessorFn: (row) => row.lastSeen ?? "",
      cell: ({ row: { original: row } }) =>
        row.lastSeen ? (
          <Time value={row.lastSeen} />
        ) : (
          <span className="text-muted-foreground">
            {t("console.memberList.never")}
          </span>
        ),
    },
  ];
  const actions: ColumnDef<MemberRow, unknown> = {
    id: "actions",
    header: () => (
      <span className="sr-only">{t("console.memberList.actions")}</span>
    ),
    enableSorting: false,
    cell: ({ row: { original: row } }) => (
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon"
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
          <DropdownMenuItem onSelect={() => addToTeam([row])}>
            {t("console.memberList.addToGroupItem")}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    ),
  };
  return [name, status, ...(kind === "agent" ? agentColumns : []), actions];
}

/** "Scout", "Scout and Ada", "3 members". */
function whom(
  rows: readonly MemberRow[],
  kind: MemberRow["kind"],
  t: Translate,
): string {
  if (rows.length === 1) return rows[0].name;
  if (rows.length === 2)
    return `${rows[0].name}${t("shared.and")}${rows[1].name}`;
  return t(
    kind === "person"
      ? "console.memberList.countPeople"
      : "console.memberList.countBots",
    { count: rows.length },
  );
}

/** A choice made inside a dialog, carried as a form field. */
function ChoiceField({
  name,
  label,
  choices,
}: {
  name: string;
  label: string;
  choices: Choice[];
}) {
  const t = useTranslator();
  const id = useId();
  const [value, setValue] = useState("");
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Select value={value} onValueChange={setValue}>
        <SelectTrigger id={id} className="w-full">
          <SelectValue
            placeholder={t("console.memberList.chooseA", { name })}
          />
        </SelectTrigger>
        <SelectContent>
          {choices.map((choice) => (
            <SelectItem key={choice.value} value={choice.value}>
              {choice.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <input
        type="hidden"
        name={name === "team" ? "group" : name}
        value={value}
      />
    </div>
  );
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
 * The organization's members, or its agents, as a table (ADR-0116), with
 * filters kept in the URL so a filtered list can be shared, and the
 * write that acts on members: adding them to a team, for the rows
 * chosen or from one row's menu.
 */
export function MemberList({
  org,
  kind,
  rows,
  filters,
  teamChoices,
  empty,
  openIdentifier,
}: {
  org: string;
  kind: MemberRow["kind"];
  rows: MemberRow[];
  filters: MemberFilters;
  /** The teams the server does not deny the caller adding to. */
  teamChoices: Choice[];
  empty: React.ReactNode;
  /** The bot whose profile is open as the page loads, by identifier. */
  openIdentifier?: string;
}) {
  const t = useTranslator();
  const router = useRouter();
  const pathname = usePathname();
  // The rows the team dialog is open for; null while it is closed.
  const [adding, setAdding] = useState<MemberRow[] | null>(null);
  const panel = useBotProfile(
    rows.find((row) => row.identifier === openIdentifier)?.grn ?? null,
  );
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
    router.push(query ? `${pathname}?${query}` : pathname);
  }

  const bulk = (selected: MemberRow[], clear: () => void) => {
    const open = () => {
      setAdding(selected);
      clear();
    };
    return teamChoices.length === 0 ? (
      <InactiveButton reason={t("console.memberList.noGroupToAdd")}>
        {t("console.memberList.addToGroup")}
      </InactiveButton>
    ) : (
      <Button type="button" variant="outline" size="sm" onClick={open}>
        {t("console.memberList.addToGroup")}
      </Button>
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
          label={
            kind === "person"
              ? t("console.memberList.tablePeople")
              : t("console.memberList.tableBots")
          }
          columns={columns(
            kind,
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
                {filters.runsOn && (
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
            actions: bulk,
          }}
        />
        <ActionDialog<AddMembersToTeamState>
          open={adding !== null}
          onOpenChange={(open) => !open && setAdding(null)}
          title={t("console.memberList.addToGroupTitle", {
            who: whom(target, kind, t),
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
                name="team"
                label={t("console.memberList.group")}
                choices={teamChoices}
              />
              <MemberFields rows={target} />
              {state.status === "done" && (
                <Refused rows={target} refused={state.refused} />
              )}
            </>
          )}
        </ActionDialog>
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
