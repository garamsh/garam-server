"use client";

import type { ChatCard } from "@/features/orgs";
import type { SeatTerms } from "@garam/design/seats/model.ts";
import type { Seat } from "@garam/design/seats/port.ts";
import { createContext, useContext, useEffect } from "react";

/** An organization the mail under the lists is from. */
export type MailOrg = { id: string; name: string };

/** One organization mail, as it is listed and read. */
export type Letter = {
  id: string;
  org: string;
  orgName: string;
  senderName: string;
  subject: string;
  body: string;
  // Empty where the platform says no time of it.
  sentAt: string;
  // A seat's request, read in the letter's place; its `body` is unused.
  seat?: {
    terms: SeatTerms;
    before?: SeatTerms;
    id: string;
    request?: string;
    version: number;
  };
  // Skills that wait for the person's bot, by its seat's name.
  skills?: { bot: string; count: number };
  // A member's application for a seat the person keeps.
  application?: Seat;
  // A bot's question that waits for the person.
  card?: ChatCard;
};

/** What the Inbox tells what is drawn under its lists, and hears back. */
export const InboxContext = createContext<{
  /** The one organization the lists are narrowed to, by its slug. */
  only?: string;
  /** Whether notices are listed above the mail, under "Earlier". */
  noticed?: boolean;
  /**
   * Says whom the mail is from: none where the organizations sent no
   * mail and none of it is missing, and undefined once it is gone.
   */
  mailFrom: (orgs: readonly MailOrg[] | undefined) => void;
  /** The mail read beside the list, by its ID. */
  opened?: string;
  open: (letter: Letter, byPointer: boolean) => void;
  /** Hands over the mail the address names, once it is listed. */
  found: (letter: Letter) => void;
}>({ mailFrom: () => {}, open: () => {}, found: () => {} });

const slug = (org: string) => org.split("/").pop();

/** What is of these organizations, gone while the lists are another's. */
export function InOrgs({
  orgs,
  children,
}: {
  /** Each organization's slug or GRN; none where it names no one. */
  orgs?: readonly string[];
  children: React.ReactNode;
}) {
  const { only } = useContext(InboxContext);
  return only && orgs?.length && !orgs.some((org) => slug(org) === only)
    ? null
    : children;
}

/**
 * Stands with the mail, so that the Inbox can offer its organizations,
 * and can tell that it is empty.
 */
export function MailFrom({ orgs }: { orgs: readonly MailOrg[] }) {
  const { mailFrom } = useContext(InboxContext);
  // A new list from the server is the same one where its names are.
  const said = JSON.stringify(
    orgs.map((one) => ({ id: slug(one.id), name: one.name })),
  );
  useEffect(() => {
    mailFrom(JSON.parse(said) as MailOrg[]);
    return () => mailFrom(undefined);
  }, [mailFrom, said]);
  return null;
}
