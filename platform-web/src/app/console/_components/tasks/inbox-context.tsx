"use client";

import { createContext, useContext, useEffect } from "react";

/** What the Inbox tells what is drawn under its lists, and hears back. */
export const InboxContext = createContext<{
  /** The one organization the lists are narrowed to, by its slug. */
  only?: string;
  /** Says the organizations sent no mail and none of it is missing. */
  noMail: (none: boolean) => void;
}>({ noMail: () => {} });

/** What is of one organization, gone while the lists are another's. */
export function InOrg({
  org,
  children,
}: {
  /** The organization's slug or GRN. */
  org: string;
  children: React.ReactNode;
}) {
  const { only } = useContext(InboxContext);
  return only && only !== org.split("/").pop() ? null : children;
}

/** Stands where no mail came, so that an empty Inbox can tell. */
export function NoMail() {
  const { noMail } = useContext(InboxContext);
  useEffect(() => {
    noMail(true);
    return () => noMail(false);
  }, [noMail]);
  return null;
}
