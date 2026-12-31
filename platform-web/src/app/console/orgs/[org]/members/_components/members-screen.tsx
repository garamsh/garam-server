"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { MoreHorizontal } from "lucide-react";

import { Rows } from "@garam/design/components/rows-loading";
import { Avatar, AvatarFallback } from "@garam/design/ui/avatar";
import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { personInitials } from "@garam/design/lib/person-initials";
import {
  addMembersToTeam,
  removeOrgMember,
  revokeInvitation,
  updateOrgMember,
  type AddMembersToTeamState,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../_components/action-dialog";
import {
  ANY,
  FindField,
  Pager,
  Pick,
} from "../../../../_components/frame/table";
import { ChoiceField } from "../../../../_components/choice-field";
import { useAddressValue, writeAddress } from "@/hooks/use-address";
import { roleLabel, type OrgRole } from "../../../../_components/role-label";
import { sendSuspension } from "../../../../_components/suspension";
import { useUndo, type UndoResult } from "../../../../_components/undo-toast";

/** One person as the list shows them, decided on the server. */
export type Person = {
  grn: string;
  name: string;
  you: boolean;
  /** Where the person's own page is. */
  href: string;
  teams: readonly { value: string; label: string }[];
  role: OrgRole;
  /** The day the person joined, worded on the server. */
  joined: string;
  /** The other roles the caller may give them; none leaves theirs fixed. */
  roleOptions: readonly OrgRole[];
  /** Whether the person's access is set aside (ADR-0366). */
  suspended: boolean;
  suspendable: boolean;
  removable: boolean;
};

/** An invitation nobody has used, worded on the server. */
export type Invitation = {
  id: string;
  role: string;
  by: string;
  sent: string;
  expires: string;
  revokeLabel: string;
};

/** How many people one page of the list holds. */
const PAGE = 50;

const STATUSES = ["active", "suspended"] as const;

const sendOf = (fields: Record<string, string>) => {
  const data = new FormData();
  for (const [key, value] of Object.entries(fields)) data.set(key, value);
  return data;
};

const answer = (
  state: { status: string; message?: string },
  done: string,
): UndoResult =>
  state.status === done
    ? { ok: true }
    : { ok: false, message: state.message ?? "" };

const ROLES = ["owner", "admin", "member"] as const;

/**
 * The organization's members as the console draws them (ADR-0116): each
 * person's role, what may be done to them, and the invitations still
 * waiting. A role change and a suspension are sent at once and offer
 * Undo; a removal and a cancelled invitation wait out the undo time,
 * since nothing could put them back.
 */
export function MembersScreen({
  org,
  people,
  teams,
  invite,
  invitations,
  invitationsFailure,
  failure,
  unreachable = false,
  teamsUnread = false,
  tabs,
  view = "members",
}: {
  org: string;
  /** Absent where they were not read. */
  people?: readonly Person[];
  /** The teams, and whether the caller may add people to each. */
  teams: readonly { value: string; label: string; addable: boolean }[];
  invite?: React.ReactNode;
  /** Absent where the caller may not invite. */
  invitations?: readonly Invitation[];
  invitationsFailure?: string;
  failure?: string;
  /** The read got no answer, so it is worth asking again. */
  unreachable?: boolean;
  /** Some team was not read, so none narrows the list. */
  teamsUnread?: boolean;
  /** The screen's tabs, which then say the counts. */
  tabs?: React.ReactNode;
  view?: "members" | "invitations";
}) {
  const t = useTranslator();
  const router = useRouter();
  const { sendNow, defer } = useUndo();
  // The filters are kept in the address, adding no step to go back
  // through.
  const askedTeam = useAddressValue("team");
  const askedRole = useAddressValue("role");
  const askedStatus = useAddressValue("status");
  // A value that is none of the choices narrows nothing.
  const team =
    !teamsUnread && teams.some((one) => one.value === askedTeam)
      ? askedTeam!
      : ANY;
  const role = ROLES.some((one) => one === askedRole) ? askedRole! : ANY;
  const setTeam = (next: string) =>
    writeAddress({ team: next === ANY ? null : next }, "replace");
  const setRole = (next: string) =>
    writeAddress({ role: next === ANY ? null : next }, "replace");
  const status = STATUSES.some((one) => one === askedStatus)
    ? askedStatus!
    : ANY;
  const setStatus = (next: string) =>
    writeAddress({ status: next === ANY ? null : next }, "replace");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(0);
  // The roles sent and not yet read back. One holds only while the read
  // still shows the role it left.
  const [sent, setSent] = useState<
    Record<string, { from: OrgRole; to: OrgRole }>
  >({});
  // The invitations whose cancel waits out the undo time.
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set());
  // The person the team dialog is open for.
  const [adding, setAdding] = useState<Person>();

  const forget = (grn: string) =>
    setSent((all) => {
      const next = { ...all };
      delete next[grn];
      return next;
    });
  const hide = (id: string, hide: boolean) =>
    setHidden((all) => {
      const next = new Set(all);
      if (hide) next.add(id);
      else next.delete(id);
      return next;
    });

  function changeRole(person: Person, to: OrgRole) {
    const from = person.role;
    const send = async (next: OrgRole) =>
      answer(
        await updateOrgMember(
          { status: "idle" },
          sendOf({ org, member: person.grn, role: next }),
        ),
        "updated",
      );
    setSent((all) => ({ ...all, [person.grn]: { from, to } }));
    const label = roleLabel(t, to).toLowerCase();
    sendNow({
      message: t("undo.roleChanging", { name: person.name, role: label }),
      done: t("undo.roleChanged", { name: person.name, role: label }),
      failed: t("undo.roleFailed", { name: person.name }),
      commit: () => send(to),
      undo: () => send(from),
      onUndo: () => {
        forget(person.grn);
        router.refresh();
      },
      onSettled: (result) => {
        if (!result.ok) forget(person.grn);
        router.refresh();
      },
    });
  }

  function suspend(person: Person) {
    const act = person.suspended ? "resume" : "suspend";
    const back = person.suspended ? "suspend" : "resume";
    const { name } = person;
    sendNow({
      message: t(act === "suspend" ? "undo.suspending" : "undo.resuming", {
        name,
      }),
      done: t(act === "suspend" ? "undo.suspended" : "undo.resumed", { name }),
      failed: t(
        act === "suspend" ? "undo.suspendFailed" : "undo.resumeFailed",
        { name },
      ),
      commit: () => sendSuspension(org, person.grn, act),
      undo: () => sendSuspension(org, person.grn, back),
      onUndo: () => router.refresh(),
      onSettled: () => router.refresh(),
    });
  }

  function remove(person: Person) {
    const { name } = person;
    defer({
      message: t("undo.removing", { name }),
      done: t("undo.removed", { name }),
      failed: t("undo.removeFailed", { name }),
      commit: async () =>
        answer(
          await removeOrgMember(
            { status: "idle" },
            sendOf({ org, member: person.grn }),
          ),
          "removed",
        ),
      leaveWith: {
        path: `/orgs/${encodeURIComponent(org)}/members/${encodeURIComponent(person.grn)}`,
      },
      onSettled: () => router.refresh(),
    });
  }

  function revoke(id: string) {
    hide(id, true);
    defer({
      message: t("undo.cancelling"),
      done: t("undo.cancelled"),
      failed: t("undo.cancelFailed"),
      commit: async () =>
        answer(
          await revokeInvitation(
            { status: "idle" },
            sendOf({ org, invitation: id }),
          ),
          "revoked",
        ),
      leaveWith: {
        path: `/orgs/${encodeURIComponent(org)}/invitations/${encodeURIComponent(id)}`,
      },
      onUndo: () => hide(id, false),
      onSettled: (result) => {
        if (!result.ok) hide(id, false);
        router.refresh();
      },
    });
  }

  const addable = teams.filter((each) => each.addable);
  const roles = ROLES.map((value) => ({
    value,
    label: roleLabel(t, value),
  }));
  const heldBy = (person: Person) => {
    const change = sent[person.grn];
    return change?.from === person.role ? change.to : person.role;
  };
  const word = query.trim().toLocaleLowerCase();
  const found = people?.filter(
    (person) =>
      person.name.toLocaleLowerCase().includes(word) &&
      (role === ANY || heldBy(person) === role) &&
      (team === ANY || person.teams.some((held) => held.value === team)) &&
      (status === ANY || person.suspended === (status === "suspended")),
  );
  // A list that has grown shorter is shown from its last page.
  const last = Math.max(0, Math.ceil((found?.length ?? 0) / PAGE) - 1);
  const shownPage = Math.min(page, last);
  const rows = found?.slice(shownPage * PAGE, (shownPage + 1) * PAGE);
  const narrow = (choose: (next: string) => void) => (next: string) => {
    setPage(0);
    choose(next);
  };
  const waiting = invitations?.filter((each) => !hidden.has(each.id));

  const menu = (person: Person) => (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={t("prefs.more", { name: person.name })}
        >
          <MoreHorizontal aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" data-console-menu="">
        <DropdownMenuItem onSelect={() => router.push(person.href)}>
          {t("console.memberList.open")}
        </DropdownMenuItem>
        {person.roleOptions.length > 0 &&
          ROLES.filter(
            (each) =>
              each !== heldBy(person) &&
              (each === person.role || person.roleOptions.includes(each)),
          ).map((each) => (
            <DropdownMenuItem
              key={each}
              onSelect={() => changeRole(person, each)}
            >
              {t("console.memberList.makeRole", {
                role: roleLabel(t, each).toLowerCase(),
              })}
            </DropdownMenuItem>
          ))}
        {addable.length > 0 && (
          <DropdownMenuItem onSelect={() => setAdding(person)}>
            {t("console.memberList.addToGroupItem")}
          </DropdownMenuItem>
        )}
        {person.suspendable && (
          <DropdownMenuItem onSelect={() => suspend(person)}>
            {t(
              person.suspended
                ? "console.memberList.resumeItem"
                : "console.memberList.suspendItem",
            )}
          </DropdownMenuItem>
        )}
        {person.removable && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              variant="destructive"
              onSelect={() => remove(person)}
            >
              {t("console.memberList.removeItem")}
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );

  const said = view === "members" ? failure : invitationsFailure;

  return (
    <>
      <section
        aria-label={t("prefs.members")}
        data-wide=""
        className="flex w-full flex-col gap-8"
      >
        <div data-page-head="" className="flex items-center gap-3">
          <h1 className="screen-title">{t("prefs.members")}</h1>
          {invite && <div className="ml-auto flex gap-2">{invite}</div>}
        </div>
        {tabs}
        {said && (
          <div className="flex items-center gap-2">
            <p role="alert" className="text-danger">
              {said}
            </p>
            {view === "members" && unreachable && (
              <Button
                type="button"
                variant="outline"
                onClick={() => router.refresh()}
              >
                {t("prefs.retry")}
              </Button>
            )}
          </div>
        )}
        {view === "members" && !(failure && !people) && (
          <div data-console-panel="">
            <div data-console-filters="">
              <FindField
                label={t("console.memberList.find")}
                value={query}
                onChange={(next) => {
                  setPage(0);
                  setQuery(next);
                }}
              />
              <Pick
                label={t("prefs.role")}
                all={t("prefs.allRoles")}
                value={role}
                choose={narrow(setRole)}
                choices={roles}
              />
              {teams.length > 0 && !teamsUnread && (
                <Pick
                  label={t("prefs.team")}
                  all={t("prefs.allTeams")}
                  value={team}
                  choose={narrow(setTeam)}
                  choices={teams}
                />
              )}
              <Pick
                label={t("console.memberList.status")}
                all={t("console.memberList.anyStatus")}
                value={status}
                choose={narrow(setStatus)}
                choices={[
                  { value: "active", label: t("console.memberList.active") },
                  {
                    value: "suspended",
                    label: t("console.memberList.suspendedChip"),
                  },
                ]}
              />
              {found && (
                <Pager
                  page={shownPage}
                  size={PAGE}
                  total={found.length}
                  go={setPage}
                />
              )}
            </div>
            {!rows ? (
              <Rows label={t("prefs.reading")} rows={3} />
            ) : rows.length === 0 ? (
              <p className="px-3.5 py-3 text-muted-foreground">
                {t("prefs.nobody")}
              </p>
            ) : (
              <table data-console-table="" aria-label={t("prefs.members")}>
                <colgroup>
                  <col className="md:w-[26%]" />
                  <col className="w-20 md:w-[14%]" />
                  <col data-wide-only="" />
                  <col className="w-28 md:w-[14%]" />
                  <col data-wide-only="" className="md:w-[14%]" />
                  <col className="w-13" />
                </colgroup>
                <thead>
                  <tr>
                    <th>{t("console.memberList.columnName")}</th>
                    <th>{t("prefs.role")}</th>
                    <th data-wide-only="">{t("console.memberList.teams")}</th>
                    <th>{t("console.memberList.status")}</th>
                    <th data-wide-only="">{t("console.memberList.joined")}</th>
                    <th>
                      <span className="sr-only">
                        {t("console.memberList.actions")}
                      </span>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((person) => (
                    <tr key={person.grn}>
                      <td>
                        <span data-console-name="">
                          <Avatar aria-hidden className="size-6">
                            <AvatarFallback className="text-[11px] font-normal">
                              {personInitials(person.name)}
                            </AvatarFallback>
                          </Avatar>
                          <Link
                            href={person.href}
                            data-name=""
                            className="truncate"
                          >
                            {person.name}
                          </Link>
                          {person.you && (
                            <span data-muted="">{t("prefs.you")}</span>
                          )}
                        </span>
                      </td>
                      <td>{roleLabel(t, heldBy(person))}</td>
                      <td
                        data-wide-only=""
                        data-muted={person.teams.length === 0 ? "" : undefined}
                      >
                        {person.teams.map((each) => each.label).join(", ") ||
                          (teamsUnread ? "" : t("console.memberList.noTeam"))}
                      </td>
                      <td>
                        <span
                          data-console-state={
                            person.suspended ? "held" : "active"
                          }
                        >
                          {t(
                            person.suspended
                              ? "console.memberList.suspendedChip"
                              : "console.memberList.active",
                          )}
                        </span>
                      </td>
                      <td data-wide-only="" data-muted="">
                        {person.joined}
                      </td>
                      <td className="!px-2.5 text-right">{menu(person)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>
        )}
        {view === "invitations" && waiting && (
          <div data-console-panel="">
            {waiting.length === 0 ? (
              <p className="px-3.5 py-3 text-muted-foreground">
                {t("admin.members.noPending")}
              </p>
            ) : (
              <table
                data-console-table=""
                aria-label={t("admin.members.pending")}
              >
                <thead>
                  <tr>
                    <th>{t("prefs.role")}</th>
                    <th data-wide-only="">{t("console.memberList.sentBy")}</th>
                    <th>{t("admin.members.sent")}</th>
                    <th data-wide-only="">{t("admin.members.expires")}</th>
                    <th>
                      <span className="sr-only">
                        {t("admin.members.actions")}
                      </span>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {waiting.map((one) => (
                    <tr key={one.id}>
                      <td>{one.role}</td>
                      <td data-wide-only="">{one.by}</td>
                      <td data-muted="">{one.sent}</td>
                      <td data-wide-only="" data-muted="">
                        {one.expires}
                      </td>
                      <td className="text-right">
                        <Button
                          type="button"
                          variant="link"
                          className="h-auto p-0"
                          aria-label={one.revokeLabel}
                          onClick={() => revoke(one.id)}
                        >
                          {t("console.memberList.cancelInvitation")}
                        </Button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>
        )}
      </section>
      <ActionDialog<AddMembersToTeamState>
        open={adding !== undefined}
        onOpenChange={(open) => !open && setAdding(undefined)}
        title={t("console.memberList.addToGroupTitle", {
          who: adding?.name ?? "",
        })}
        description={<p>{t("console.memberList.addToGroupBody")}</p>}
        action={addMembersToTeam}
        initialState={{ status: "idle" }}
        fields={{ org, member: adding?.grn ?? "" }}
        confirmLabel={t("console.memberList.addToGroup")}
        pendingLabel={t("console.membership.adding")}
        done={(state) => state.status === "done" && state.refused.length === 0}
        outcome={(state) =>
          state.status === "done" ? t("console.memberList.addedOne") : null
        }
      >
        {(state) => (
          <>
            <ChoiceField
              name="group"
              label={t("console.memberList.group")}
              placeholder={t("console.memberList.chooseA", {
                name: t("console.memberList.group"),
              })}
              choices={addable}
            />
            {state.status === "done" &&
              state.refused.map((entry) => (
                <p key={entry.member} role="alert" className="text-danger">
                  {entry.message}
                </p>
              ))}
          </>
        )}
      </ActionDialog>
    </>
  );
}
