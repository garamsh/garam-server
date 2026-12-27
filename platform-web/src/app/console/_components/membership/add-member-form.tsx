"use client";

import { useActionState, useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Button } from "@garam/design/ui/button";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "@garam/design/ui/select";
import type { AddGroupMemberState } from "@/features/orgs/actions";

import type { Candidate } from "@/features/orgs";
import type { MessageKey } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

import { SCOPE_KIND, type MembershipScope } from "./scope";

const initialState: AddGroupMemberState = { status: "idle" };

/** A choice, and the answer on screen when it was made. */
type Pick = { grn: string; at: AddGroupMemberState };

/** Whom a submission named, and the answer on screen when it was sent. */
type Sent = { name: string; at: AddGroupMemberState };

/**
 * The plural nouns a caller may refuse as unlisted. A closed set, so
 * the catalogue names every kind a caller can send.
 */
export type UnlistedKind = "members" | "agents" | "registered bots";

const UNLISTED_LABEL: Record<UnlistedKind, MessageKey> = {
  members: "console.membership.unlistedMembers",
  agents: "console.membership.unlistedAgents",
  "registered bots": "console.membership.unlistedRegisteredBots",
};

/**
 * Adds a member or an agent of this organization to a group or a
 * project, chosen by name under its type. Only members and agents it
 * does not already hold are offered, so a member cannot be chosen
 * twice.
 *
 * The choice is sent from a hidden input in the form, so the form posts
 * before hydration as after it. React resets the form after its action,
 * and the select answers a reset with its empty default, which is no
 * choice and is ignored: a refused choice stays chosen. An addition
 * clears the choice and says whom it added beside the button.
 */
export function AddMemberForm({
  org,
  scope,
  candidates,
  unlisted,
}: {
  org: string;
  scope: MembershipScope;
  candidates: Candidate[];
  /** The kinds whose list garam refused the caller, as plural nouns. */
  unlisted: readonly UnlistedKind[];
}) {
  const t = useTranslator();
  const kind = SCOPE_KIND[scope.kind];
  const [state, formAction, pending] = useActionState(
    refuseUnsent(kind.add),
    initialState,
  );
  const [chosen, setChosen] = useState<Pick | null>(null);
  const [sent, setSent] = useState<Sent | null>(null);
  // A choice holds while it is still offered and no addition has
  // answered since it was made; a refusal keeps it.
  const choice =
    chosen !== null &&
    candidates.some((candidate) => candidate.grn === chosen.grn) &&
    (state === chosen.at || state.status === "error")
      ? chosen.grn
      : "";
  // Read at submission: an added member is no longer offered.
  const added =
    sent !== null && state !== sent.at && state.status === "idle"
      ? sent.name
      : null;
  const noun = t(kind.noun);
  const groups = [
    {
      label: t("console.membership.groupMembers"),
      entries: candidates.filter((candidate) => candidate.kind === "person"),
    },
    {
      label: t("console.membership.groupAgents"),
      entries: candidates.filter((candidate) => candidate.kind === "agent"),
    },
  ].filter((group) => group.entries.length > 0);

  // The refused kinds as the catalogue names them, joined in the
  // reader's language.
  const words = unlisted.map((word) => t(UNLISTED_LABEL[word]));
  const names =
    words.length < 2
      ? words.join("")
      : `${words.slice(0, -1).join(", ")}${t("shared.and")}${words.at(-1)}`;

  const notes = [
    ...(unlisted.length > 0
      ? [t("console.membership.unlistedNote", { names })]
      : []),
  ];

  return (
    <section
      aria-labelledby="add-member-title"
      className="flex flex-col gap-3 rounded-xl border bg-card p-4"
    >
      <h2 id="add-member-title" className="text-base">
        {t("console.membership.addTitle")}
      </h2>
      {candidates.length === 0 ? (
        <div className="flex flex-col gap-1 text-muted-foreground">
          {notes.map((note) => (
            <p key={note}>{note}</p>
          ))}
          <p>
            {notes.length > 0
              ? t("console.membership.noneOutside", { noun })
              : t("console.membership.allIn", { noun })}
          </p>
        </div>
      ) : (
        <form
          action={formAction}
          onSubmit={() => {
            const name = candidates.find((c) => c.grn === choice)?.name;
            setSent(name === undefined ? null : { name, at: state });
          }}
          className="flex flex-col gap-3 sm:flex-row sm:items-start"
        >
          <input type="hidden" name="org" value={org} />
          <input type="hidden" name={kind.field} value={scope.id} />
          <input type="hidden" name="member" value={choice} />
          <FormField
            label={t("console.membership.memberOrAgent")}
            hint={notes.length > 0 ? notes.join(" ") : undefined}
            error={state.status === "error" ? state.message : undefined}
            className="min-w-0 sm:max-w-sm"
          >
            {(control) => (
              <Select
                value={choice}
                onValueChange={(value) => {
                  // The form's reset answers with the empty default; no
                  // option is empty, so that is not a choice.
                  if (value === "") return;
                  setChosen({ grn: value, at: state });
                }}
              >
                <SelectTrigger {...control} className="w-full">
                  <SelectValue
                    placeholder={t("console.membership.chooseWho")}
                  />
                </SelectTrigger>
                <SelectContent>
                  {groups.map((group) => (
                    <SelectGroup key={group.label}>
                      <SelectLabel>{group.label}</SelectLabel>
                      {group.entries.map((candidate) => (
                        <SelectItem key={candidate.grn} value={candidate.grn}>
                          <span>{candidate.name}</span>{" "}
                          <span className="font-mono text-xs text-muted-foreground">
                            {candidate.identifier}
                          </span>
                          {candidate.note && (
                            <span className="text-muted-foreground">
                              {" "}
                              ({candidate.note})
                            </span>
                          )}
                          {candidate.owner && (
                            <span className="text-muted-foreground">
                              {" "}
                              (
                              {t("console.membership.owner", {
                                owner: candidate.owner,
                              })}
                              )
                            </span>
                          )}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  ))}
                </SelectContent>
              </Select>
            )}
          </FormField>
          <div className="flex items-center gap-3 sm:pt-6">
            <Button type="submit" disabled={pending}>
              {pending
                ? t("console.membership.adding")
                : t("console.membership.addTo", { noun })}
            </Button>
            <span role="status" className="text-muted-foreground">
              {added !== null
                ? t("console.membership.added", { name: added })
                : ""}
            </span>
          </div>
        </form>
      )}
    </section>
  );
}
