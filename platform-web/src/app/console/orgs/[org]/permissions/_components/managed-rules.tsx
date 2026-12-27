"use client";

import { ChevronRightIcon } from "lucide-react";
import Link from "next/link";
import { useState } from "react";

import { SettingsButton, SettingsRow } from "@garam/design/settings/frame.tsx";

import type { IamRoleLink } from "@/features/orgs";
import { useTranslator } from "@/lib/messages/locale-context";

import { ruleSentence, type RuleNames } from "./rule-sentence";

/** One rule the platform wrote, as the fold lists it. */
export type ManagedRule = { id: string; name: string; href: string };

/** The rules one thing in the platform writes. */
export type ManagedGroup = {
  key: string;
  title: string;
  about: string;
  count: number;
  /**
   * Absent where the group is only said: its rules have no sentence and
   * no page a person can act on.
   */
  rules?: ManagedRule[];
  /** Whether its rules are role links, so worth reading for a sentence. */
  links?: boolean;
};

// The server reads this many at once.
const STEP = 20;

const ROW =
  "flex min-h-16 w-full items-center gap-3 px-4 py-2 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset";

function Heading({ group }: { group: ManagedGroup }) {
  return (
    <span className="min-w-0 flex-1">
      <span className="flex items-center gap-2 text-sm font-semibold">
        {group.title}
        <span className="font-normal text-muted-foreground">{group.count}</span>
      </span>
      <span className="mt-0.5 block text-xs break-words text-muted-foreground">
        {group.about}
      </span>
    </span>
  );
}

/**
 * A group of rules the platform wrote, folded to what it is and how
 * many. Unfolding lists its rules, twenty at a time; the role links
 * among them are read then, and said as sentences. A rule that was not
 * read, or names something the screen cannot, keeps its own name.
 */
export function ManagedRuleGroup({
  org,
  group,
  names,
}: {
  org: string;
  group: ManagedGroup;
  names: RuleNames;
}) {
  const t = useTranslator();
  const [open, setOpen] = useState(false);
  const [shown, setShown] = useState(STEP);
  const [links, setLinks] = useState<Record<string, IamRoleLink>>({});
  const { rules } = group;

  if (!rules) {
    return (
      <div className={ROW}>
        <Heading group={group} />
      </div>
    );
  }

  const read = async (from: number) => {
    if (!group.links) return;
    const ids = rules.slice(from, from + STEP).map((rule) => rule.id);
    if (ids.length === 0) return;
    const query = new URLSearchParams({ org, ids: ids.join(",") });
    try {
      const response = await fetch(`/reads/iam-rules?${query}`);
      if (!response.ok) return;
      const body = (await response.json()) as {
        links: Record<string, IamRoleLink>;
      };
      setLinks((held) => ({ ...held, ...body.links }));
    } catch {
      // The rows keep their names.
    }
  };

  return (
    <div>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => {
          if (!open && shown === STEP) void read(0);
          setOpen(!open);
        }}
        className={`${ROW} cursor-pointer`}
      >
        <Heading group={group} />
        <ChevronRightIcon
          aria-hidden
          className={
            open
              ? "size-4 shrink-0 rotate-90 text-muted-foreground"
              : "size-4 shrink-0 text-muted-foreground"
          }
        />
      </button>
      {open && (
        <ul aria-label={group.title} className="pl-4">
          {rules.slice(0, shown).map((rule) => {
            const link = links[rule.id];
            return (
              <li key={rule.id} className="border-t">
                <SettingsRow
                  title={
                    <Link
                      href={rule.href}
                      className="inline-flex min-h-6 items-center font-normal underline-offset-4 outline-none hover:underline focus-visible:underline"
                    >
                      {(link && ruleSentence(t, link, names)) || rule.name}
                    </Link>
                  }
                />
              </li>
            );
          })}
          {rules.length > shown && (
            <li className="border-t px-4 py-2">
              <SettingsButton
                type="button"
                onClick={() => {
                  void read(shown);
                  setShown(shown + STEP);
                }}
              >
                {t("permissions.more")}
              </SettingsButton>
            </li>
          )}
        </ul>
      )}
    </div>
  );
}
