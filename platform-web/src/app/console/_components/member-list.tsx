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
import { updateOrgMember, removeOrgMember } from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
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
  revokeInvitation,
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
import { roleLabel, type OrgRole } from "./role-label";
import { sendSuspension } from "./suspension";
import { useUndo, type UndoResult } from "./undo-toast";

/** One person or agent as the list shows it, decided on the server. */
export type MemberRow = {
  /** An invitation is a row that is not yet a member: no page, no team. */
  kind: "person" | "agent" | "invitation";
  grn: string;
  identifier: string;
  name: string;
  href: string;
  /** A person's role, or an agent's one derived state. */
  status: { tone: StatusTone; label: string; working?: boolean };
  /** What holds an agent, keyed for the filter; none for a person. */
  runsOn: { key: string; label: string } | null;
  /** When the person or bot was last active; none before any. */
  lastSeen?: string | null;
  /** A person's role, set where the list may change it. */
  role?: OrgRole;
  /** The roles the caller may give this person; none leaves the role fixed. */
  roleOptions?: readonly OrgRole[];
  /** Whether the caller may remove this person from the organization. */
  removable?: boolean;
  /** Whether the person's access is set aside (ADR-0366). */
  suspended?: boolean;
  /** Whether the caller may suspend or resume this person. */
  suspendable?: boolean;
  /** The names of the teams a member is in. */
  teams?: readonly string[];
  /** Who brought the member in: their inviter, or a bot's maker. */
  source?: string | null;
  /** An invitation's id, for the one that can still be cancelled. */
  invitationId?: string;
  /** Whether the caller may cancel this invitation. */
  cancellable?: boolean;
  /** The settings a declared bot's row menu leads to. */
  declaredSettingsHref?: string;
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
  /** The role filtered on and the roles to choose; only the members list has them. */
  role?: string;
  roles?: Choice[];
  /** The kind chip chosen, carried so a filter does not drop it. */
  kind?: string;
};

/** What a list holds: people, bots, or the two in one table. */
type ListKind = "person" | "agent" | "mixed";

/** The filter value meaning "no filter", since an option cannot be "". */
const ANY = "any";

const sendOf = (fields: Record<string, string>) => {
  const data = new FormData();
  for (const [key, value] of Object.entries(fields)) data.set(key, value);
  return data;
};

/**
 * A person's role as a select in their row: the change is sent at once
 * and its toast offers Undo, which sends the role they had.
 */
function RoleSelect({ org, row }: { org: string; row: MemberRow }) {
  const t = useTranslator();
  const router = useRouter();
  const hydrated = useHydrated();
  const { sendNow } = useUndo();
  const from = row.role as OrgRole;
  const [value, setValue] = useState<OrgRole>(from);
  const send = async (to: OrgRole): Promise<UndoResult> => {
    const state = await updateOrgMember(
      { status: "idle" },
      sendOf({ org, member: row.grn, role: to }),
    );
    return state.status === "updated"
      ? { ok: true }
      : { ok: false, message: state.status === "error" ? state.message : "" };
  };
  const options = [from, ...(row.roleOptions ?? []).filter((r) => r !== from)];
  return (
    <Select
      value={value}
      disabled={!hydrated}
      onValueChange={(next) => {
        const to = next as OrgRole;
        setValue(to);
        const label = roleLabel(t, to).toLowerCase();
        sendNow({
          message: t("undo.roleChanging", { name: row.name, role: label }),
          done: t("undo.roleChanged", { name: row.name, role: label }),
          failed: t("undo.roleFailed", { name: row.name }),
          commit: () => send(to),
          undo: () => send(from),
          onUndo: () => {
            setValue(from);
            router.refresh();
          },
          onSettled: (result) => {
            if (!result.ok) setValue(from);
            router.refresh();
          },
        });
      }}
    >
      <SelectTrigger
        size="sm"
        className="h-7 w-28"
        aria-label={t("console.memberList.roleOf", { name: row.name })}
      >
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {options.map((role) => (
          <SelectItem key={role} value={role}>
            {roleLabel(t, role)}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/**
 * Suspends a person, or resumes them: sent at once, and its toast
 * offers Undo, which sends the other.
 */
function SuspendItem({ org, row }: { org: string; row: MemberRow }) {
  const t = useTranslator();
  const router = useRouter();
  const { sendNow } = useUndo();
  const act = row.suspended ? "resume" : "suspend";
  const back = row.suspended ? "suspend" : "resume";
  const toggle = () =>
    sendNow({
      message: t(act === "suspend" ? "undo.suspending" : "undo.resuming", {
        name: row.name,
      }),
      done: t(act === "suspend" ? "undo.suspended" : "undo.resumed", {
        name: row.name,
      }),
      failed: t(
        act === "suspend" ? "undo.suspendFailed" : "undo.resumeFailed",
        { name: row.name },
      ),
      commit: () => sendSuspension(org, row.grn, act),
      undo: () => sendSuspension(org, row.grn, back),
      onUndo: () => router.refresh(),
      onSettled: () => router.refresh(),
    });
  return (
    <DropdownMenuItem onSelect={toggle}>
      {t(
        act === "suspend"
          ? "console.memberList.suspendItem"
          : "console.memberList.resumeItem",
      )}
    </DropdownMenuItem>
  );
}

/** Removes a person from the organization after the undo delay. */
function RemoveItem({ org, row }: { org: string; row: MemberRow }) {
  const t = useTranslator();
  const router = useRouter();
  const { defer } = useUndo();
  const remove = () =>
    defer({
      message: t("undo.removing", { name: row.name }),
      done: t("undo.removed", { name: row.name }),
      failed: t("undo.removeFailed", { name: row.name }),
      commit: async () => {
        const state = await removeOrgMember(
          { status: "idle" },
          sendOf({ org, member: row.grn }),
        );
        return state.status === "removed"
          ? { ok: true }
          : {
              ok: false,
              message: state.status === "error" ? state.message : "",
            };
      },
      leaveWith: {
        path: `/orgs/${encodeURIComponent(org)}/members/${encodeURIComponent(row.grn)}`,
      },
      onSettled: () => router.refresh(),
    });
  return (
    <DropdownMenuItem variant="destructive" onSelect={remove}>
      {t("console.memberList.removeItem")}
    </DropdownMenuItem>
  );
}

/**
 * Cancels an invitation after the undo delay: a cancelled link cannot be
 * revived, so nothing is sent before then and the row is hidden meanwhile.
 */
function CancelItem({
  org,
  row,
  hide,
}: {
  org: string;
  row: MemberRow;
  hide: (id: string, hidden: boolean) => void;
}) {
  const t = useTranslator();
  const router = useRouter();
  const { defer } = useUndo();
  const id = row.invitationId as string;
  const cancel = () => {
    hide(id, true);
    defer({
      message: t("undo.cancelling"),
      done: t("undo.cancelled"),
      failed: t("undo.cancelFailed"),
      commit: async () => {
        const state = await revokeInvitation(
          { status: "idle" },
          sendOf({ org, invitation: id }),
        );
        return state.status === "revoked"
          ? { ok: true }
          : {
              ok: false,
              message: state.status === "error" ? state.message : "",
            };
      },
      leaveWith: {
        path: `/orgs/${encodeURIComponent(org)}/invitations/${encodeURIComponent(id)}`,
      },
      onUndo: () => hide(id, false),
      onSettled: (result) => {
        if (!result.ok) hide(id, false);
        router.refresh();
      },
    });
  };
  return (
    <DropdownMenuItem variant="destructive" onSelect={cancel}>
      {t("admin.members.cancel")}
    </DropdownMenuItem>
  );
}

function RowActions({
  org,
  row,
  addToTeam,
  hide,
}: {
  org: string;
  row: MemberRow;
  addToTeam: (rows: MemberRow[]) => void;
  hide: (id: string, hidden: boolean) => void;
}) {
  const t = useTranslator();
  if (row.kind === "invitation") {
    return row.cancellable ? (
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
          <CancelItem org={org} row={row} hide={hide} />
        </DropdownMenuContent>
      </DropdownMenu>
    ) : null;
  }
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
        {row.suspendable && <SuspendItem org={org} row={row} />}
        {row.removable && <RemoveItem org={org} row={row} />}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function columns(
  org: string,
  kind: ListKind,
  addToTeam: (rows: MemberRow[]) => void,
  hide: (id: string, hidden: boolean) => void,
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
    cell: ({ row: { original: row } }) =>
      row.kind === "invitation" ? (
        <div className="flex min-w-0 items-center gap-2.5">
          <span className="min-w-0 font-medium text-muted-foreground wrap-anywhere">
            {row.name}
          </span>
          <span className="shrink-0 rounded-sm border px-1 text-xs text-muted-foreground">
            {t("console.memberList.invitedTag")}
          </span>
        </div>
      ) : (
        <div className="flex min-w-0 flex-col gap-1">
          <div className="flex max-w-90 min-w-0 items-center gap-2.5">
            <MemberMark
              kind={row.kind}
              grn={row.grn}
              name={row.name}
              size={28}
            />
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
                className="min-w-0 truncate rounded-sm text-left font-medium underline-offset-4 outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50 max-sm:min-h-11"
              >
                {row.name}
              </button>
            ) : (
              <Link
                href={row.href}
                className="min-w-0 truncate font-medium underline-offset-4 hover:underline focus-visible:underline max-sm:inline-flex max-sm:min-h-11 max-sm:items-center"
              >
                {row.name}
              </Link>
            )}
            {kind === "mixed" && row.kind === "agent" && (
              <span className="shrink-0 rounded-sm border px-1 text-xs text-muted-foreground">
                {t("console.memberList.botTag")}
              </span>
            )}
          </div>
          {/* Where the status and place columns are not drawn, they
            stand under the name, so one row says all three. */}
          {row.profile && (
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1 pb-1 pl-[38px] sm:hidden">
              <StatusDot {...row.status} />
              <PlaceTag
                place={row.profile.place}
                name={row.profile.placeName}
              />
            </div>
          )}
        </div>
      ),
  };
  const status: ColumnDef<MemberRow, unknown> = {
    id: "status",
    header:
      kind === "person"
        ? t("console.memberList.columnRole")
        : kind === "mixed"
          ? t("console.memberList.columnRoleStatus")
          : t("console.memberList.columnStatus"),
    accessorFn: (row) => row.status.label,
    meta: { className: kind === "agent" ? "max-sm:hidden" : "w-[14%]" },
    cell: ({ row: { original: row } }) => (
      <div className="flex flex-col items-start gap-1">
        {row.role && row.roleOptions && row.roleOptions.length > 0 ? (
          // The select holds its own value: a role read anew starts it
          // over.
          <RoleSelect key={row.role} org={org} row={row} />
        ) : (
          <StatusDot {...row.status} />
        )}
        {row.suspended && (
          <span className="rounded-sm border px-1 text-xs text-muted-foreground">
            {t("console.memberList.suspendedChip")}
          </span>
        )}
      </div>
    ),
  };
  const agentColumns: ColumnDef<MemberRow, unknown>[] = [
    {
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
    },
  ];
  const actions: ColumnDef<MemberRow, unknown> = {
    id: "actions",
    header: () => (
      <span className="sr-only">{t("console.memberList.actions")}</span>
    ),
    enableSorting: false,
    cell: ({ row: { original: row } }) => (
      <RowActions org={org} row={row} addToTeam={addToTeam} hide={hide} />
    ),
  };
  const seen: ColumnDef<MemberRow, unknown> = {
    id: "seen",
    header: t("console.memberList.columnLastActive"),
    accessorFn: (row) => row.lastSeen ?? "",
    meta: { className: "max-sm:hidden" },
    cell: ({ row: { original: row } }) =>
      row.lastSeen ? (
        <Time value={row.lastSeen} />
      ) : (
        <span className="text-muted-foreground">—</span>
      ),
  };
  const teams: ColumnDef<MemberRow, unknown> = {
    id: "teams",
    header: t("console.memberList.columnTeams"),
    accessorFn: (row) => (row.teams ?? []).join(" "),
    meta: { className: "w-[22%]" },
    cell: ({ row: { original: row } }) =>
      row.teams && row.teams.length > 0 ? (
        <span className="wrap-anywhere">{row.teams.join(", ")}</span>
      ) : (
        <span className="text-muted-foreground">—</span>
      ),
  };
  const source: ColumnDef<MemberRow, unknown> = {
    id: "source",
    header: t("console.memberList.columnSource"),
    accessorFn: (row) => row.source ?? "",
    meta: { className: "w-[18%]" },
    cell: ({ row: { original: row } }) =>
      row.source ? (
        <span className="wrap-anywhere">{row.source}</span>
      ) : (
        <span className="text-muted-foreground">—</span>
      ),
  };
  if (kind === "mixed") {
    return [
      name,
      teams,
      status,
      source,
      { ...seen, meta: { className: "w-[14%]" } },
      { ...actions, meta: { className: "w-[4%]" } },
    ];
  }
  return [name, status, ...(kind === "agent" ? agentColumns : []), actions];
}

/** "Scout", "Scout and Ada", "3 members". */
function whom(
  rows: readonly MemberRow[],
  kind: ListKind,
  t: Translate,
): string {
  if (rows.length === 1) return rows[0].name;
  if (rows.length === 2)
    return `${rows[0].name}${t("shared.and")}${rows[1].name}`;
  return t(
    kind === "agent"
      ? "console.memberList.countBots"
      : "console.memberList.countPeople",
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
  kind: ListKind;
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
  // The invitations whose cancel waits out the undo time.
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set());
  const hide = (id: string, hide: boolean) =>
    setHidden((all) => {
      const next = new Set(all);
      if (hide) next.add(id);
      else next.delete(id);
      return next;
    });
  const shown = rows.filter(
    (row) => !row.invitationId || !hidden.has(row.invitationId),
  );
  const panel = useBotProfile(
    rows.find((row) => row.identifier === openIdentifier)?.grn ?? null,
  );
  // The open profile is read from the rows now listed, so one that left
  // the list, or another organization's, closes itself.
  const opened = rows.find((row) => row.grn === panel.grn)?.profile;

  function setFilter(name: "team" | "runs" | "role", value: string) {
    const next = new URLSearchParams();
    const current = {
      team: filters.team,
      runs: filters.runs,
      role: filters.role ?? "",
      kind: filters.kind ?? "",
    };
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
  const filtered = filters.team !== "" || filters.runs !== "" || !!filters.role;
  const nothing = rows.length === 0 && !filtered;

  return (
    <div className="flex items-start gap-6">
      <div className="flex min-w-0 flex-1 flex-col gap-4">
        <DataTable
          label={
            kind === "agent"
              ? t("console.memberList.tableBots")
              : t("console.memberList.tablePeople")
          }

          columns={columns(
            org,
            kind,
            setAdding,
            hide,
            (row, from) => panel.open(row.grn, from),
            opened ? panel.grn : null,
            t,
          )}
          isOpen={(row) => opened !== undefined && row.grn === panel.grn}
          data={shown}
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
                {filters.roles && (
                  <FilterSelect
                    label={t("console.memberList.columnRole")}
                    value={filters.role ?? ""}
                    choices={filters.roles}
                    onChange={(value) => setFilter("role", value)}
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
            enabled: (row) => row.kind !== "invitation",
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
