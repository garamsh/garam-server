"use client";

import { useEffect, useState } from "react";

import {
  searchOrgObjects,
  type FoundKind,
  type ObjectSearch,
} from "@/features/orgs/actions";
import type { MessageKey } from "@/lib/messages";

/**
 * How each kind found is listed: its heading, where one opens, and the
 * list page that holds the rest.
 */
export const OBJECT_KIND: Record<
  FoundKind,
  { heading: MessageKey; open: (id: string) => string; list: string }
> = {
  person: {
    heading: "nav.members",
    open: (id) => `people/${id}`,
    list: "people",
  },
  bot: {
    heading: "nav.bots",
    open: (id) => `agents/${id}`,
    list: "agents",
  },
  team: {
    heading: "nav.groups",
    open: (id) => `teams/${id}`,
    list: "teams",
  },
  policy: {
    heading: "nav.permissions",
    open: (id) => `permissions/${id}`,
    list: "permissions",
  },
  project: {
    heading: "nav.projects",
    open: (id) => `projects/${id}`,
    list: "projects",
  },
};

/** How long typing rests before the palette asks garam. */
const SEARCH_DELAY_MS = 200;

/**
 * Searches the organization's objects once something is typed and
 * typing rests, and answers only for what is typed now: an answer to
 * an earlier query is never shown under a later one.
 */
export function useObjectSearch(org: string | null, query: string) {
  const term = query.trim();
  const [answer, setAnswer] = useState<{
    term: string;
    search: ObjectSearch;
  } | null>(null);
  useEffect(() => {
    if (org === null || term === "") return;
    let live = true;
    const timer = setTimeout(() => {
      searchOrgObjects(org, term).then(
        (search) => live && setAnswer({ term, search }),
        () => live && setAnswer({ term, search: { status: "unanswered" } }),
      );
    }, SEARCH_DELAY_MS);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [org, term]);
  const search = answer?.term === term ? answer.search : null;
  return {
    searching: org !== null && term !== "" && search === null,
    search,
  };
}
