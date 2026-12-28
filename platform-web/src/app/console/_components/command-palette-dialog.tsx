"use client";

import { Command as CommandPrimitive } from "cmdk";
import {
  Archive,
  Brain,
  Building2,
  Calendar,
  FolderGit2,
  Monitor,
  Moon,
  Plus,
  Search,
  SquareCheck,
  Sun,
  Trash2,
} from "lucide-react";
import { useRouter } from "next/navigation";
import { Dialog as DialogPrimitive } from "radix-ui";
import { useEffect, useRef, useState } from "react";

import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandItem,
  CommandList,
} from "@garam/design/ui/command";
import { Kbd } from "@garam/design/ui/kbd";
import {
  SECTION_ICONS,
  SECTION_WORDS,
  type OrganizationKey,
} from "@garam/design/settings/sections.ts";

import { MemberMark } from "@/components/member-mark";
import {
  listMyCoworkAgenda,
  searchOrgObjects,
  type FoundKind,
  type FoundObject,
  type ObjectSearch,
} from "@/features/orgs/actions";
import { useTheme } from "@/hooks/use-theme";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";
import type { MessageKey } from "@/lib/messages";

import { TYPE_ICON, coworkHref } from "./cowork/links";
import { useNewPage } from "./cowork/new-page";
import { useShellCowork } from "./cowork/report";
import { orgHref, type ConsoleOrg } from "./navigation";
import { useOrgShell } from "./org-shell";
import { usePageActions } from "./page-actions";
import {
  consoleScreens,
  organizationScreens,
  organizationSection,
  settingsHref,
} from "./settings/nav";
import { menuItems, SHELL_MENU } from "./shell-menu";

/**
 * How each kind found is listed: its heading, where one opens, and the
 * list page that holds the rest.
 */
const OBJECT_KIND: Record<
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
function useObjectSearch(org: string | null, query: string) {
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

/**
 * The caller's schedules and to-dos, which no screen lists (ADR-0416):
 * the groups whose name what is typed begins, read the first time one
 * is named.
 */
function useMine(org: string | null, query: string) {
  const t = useTranslator();
  const term = query.trim().toLowerCase();
  const named = MINE.filter(
    ({ heading }) => term !== "" && t(heading).toLowerCase().startsWith(term),
  );
  const wanted = org !== null && named.length > 0;
  const [answer, setAnswer] = useState<{
    org: string;
    mine: Awaited<ReturnType<typeof listMyCoworkAgenda>>;
  } | null>(null);
  useEffect(() => {
    if (!wanted || org === null) return;
    let live = true;
    listMyCoworkAgenda(org).then(
      (mine) => live && setAnswer({ org, mine }),
      () => {},
    );
    return () => {
      live = false;
    };
  }, [org, wanted]);
  if (answer?.org !== org) return [];
  return named.map((group) => ({ ...group, rows: answer.mine[group.list] }));
}

const MINE = [
  { list: "schedule", heading: "cowork.home.mySchedule", icon: Calendar },
  { list: "todos", heading: "cowork.home.myTodos", icon: SquareCheck },
] as const;

// A meeting says its date and time, a to-do its day, which reads as that
// day's midnight in UTC.
const whenSaid = (list: string, at: string, locale: string) =>
  new Intl.DateTimeFormat(
    locale,
    list === "schedule"
      ? {
          month: "short",
          day: "numeric",
          weekday: "short",
          hour: "2-digit",
          minute: "2-digit",
        }
      : { month: "short", day: "numeric", timeZone: "UTC" },
  ).format(new Date(at));

/** A found object's mark: a member's shape, or its section's icon. */
function ObjectMark({
  kind,
  object,
}: {
  kind: FoundKind;
  object: FoundObject;
}) {
  switch (kind) {
    case "project":
      return <FolderGit2 />;
    default:
      return (
        <MemberMark
          kind={kind === "bot" ? "agent" : kind}
          grn={object.grn}
          name={object.name}
          size={20}
        />
      );
  }
}

/**
 * The words besides its name that find a section: what a person types
 * for what they want to do there ("invite" finds Members).
 */
const SECTION_TERMS: Readonly<Record<string, MessageKey>> = {
  members: "palette.terms.members",
  teams: "palette.terms.teams",
  permissions: "palette.terms.permissions",
  audit: "palette.terms.audit",
  connectors: "palette.terms.connectors",
  settings: "palette.terms.settings",
};

/**
 * Matches an entry when the query appears in one of its words as typed,
 * case aside: "temp" finds Templates, and "tmpl" finds nothing. cmdk's
 * own scoring matches any scattered letters, which lists most of the
 * console for a two-letter query.
 */
export function paletteFilter(
  _value: string,
  search: string,
  keywords?: string[],
): number {
  const query = search.trim().toLowerCase();
  if (!query) return 1;
  return (keywords ?? []).some((keyword) =>
    keyword.toLowerCase().includes(query),
  )
    ? 1
    : 0;
}

/**
 * The palette itself, loaded the first time it opens so cmdk ships with
 * no page. Composed from the Radix dialog rather than the CLI's
 * CommandDialog, which renders its title outside the dialog and frames
 * its input as a field.
 */
export function CommandPaletteDialog({
  open,
  onOpenChange,
  actionsOnly,
  coworkOnly = false,
  org,
  orgs,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Lists the page's actions and nothing else. */
  actionsOnly: boolean;
  /** Looks through Cowork's pages and files and nothing else. */
  coworkOnly?: boolean;
  /** The organization on screen, when the caller holds it. */
  org: string | null;
  orgs: readonly ConsoleOrg[] | null;
}) {
  const router = useRouter();
  const t = useTranslator();
  const { setTheme } = useTheme();
  const shell = useOrgShell(org);
  const actions = usePageActions();
  const [search, setSearch] = useState("");
  // Whether the palette looks through everything it can.
  const all = !actionsOnly && !coworkOnly;
  const mine = useMine(all ? org : null, search);
  const locale = useLocale();
  // A page action opens its own dialog once this one has closed, so
  // the two never hold focus at once.
  const deferred = useRef<(() => void) | null>(null);

  function run(action: () => void) {
    onOpenChange(false);
    action();
  }

  // What Cowork reported, while its pages are on screen.
  const cowork = useShellCowork();
  const create = useNewPage(cowork?.org ?? "", cowork, (href) =>
    router.push(href),
  );

  const hidden = new Set(shell?.hidden);
  const sections = org
    ? [
        ...SHELL_MENU.flatMap((entry) =>
          entry.href
            ? [{ ...entry, segment: entry.id, href: entry.href }]
            : menuItems(entry, hidden).map((item) => ({
                ...item,
                icon: entry.icon,
                href: orgHref(org, item.segment),
              })),
        ),
      ]
    : [];
  const screenSections = (keys: readonly OrganizationKey[]) =>
    org
      ? keys.map((key) => ({
          segment: organizationSection(key),
          label: SECTION_WORDS[key],
          icon: SECTION_ICONS[key],
          href: settingsHref(key, org),
        }))
      : [];
  // The organization's screens by the names their menu has: the garam
  // console's for who manages it, and a member's in their settings.
  const managed = consoleScreens(shell?.role ?? null, hidden);
  const groups = [
    {
      heading: "palette.group.goTo" as const,
      entries: [
        ...sections,
        ...screenSections(
          managed.length > 0
            ? []
            : organizationScreens(shell?.role ?? null, hidden),
        ),
      ],
    },
    { heading: "shell.console" as const, entries: screenSections(managed) },
  ];
  // Objects are found, not browsed: an organization lists too many to
  // scroll, so they are searched for once something is typed.
  const { searching, search: found } = useObjectSearch(
    actionsOnly ? null : org,
    search,
  );

  return (
    <DialogPrimitive.Root open={open} onOpenChange={onOpenChange}>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay className="fixed inset-0 z-50 bg-foreground/10 data-[state=open]:animate-in data-[state=open]:fade-in-0 dark:bg-black/40" />
        <DialogPrimitive.Content
          data-slot="command-palette"
          onCloseAutoFocus={(event) => {
            const action = deferred.current;
            deferred.current = null;
            if (action) {
              event.preventDefault();
              action();
            }
          }}
          className="fixed top-[15%] left-1/2 z-50 w-[calc(100%-2rem)] max-w-lg -translate-x-1/2 overflow-hidden rounded-xl bg-popover text-popover-foreground shadow-lg ring-1 ring-foreground/10 outline-none data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95"
        >
          <DialogPrimitive.Title className="sr-only">
            {actionsOnly
              ? t("palette.title.actions")
              : coworkOnly
                ? t("cowork.find")
                : t("palette.title.search")}
          </DialogPrimitive.Title>
          <DialogPrimitive.Description className="sr-only">
            {actionsOnly
              ? t("palette.description.actions")
              : t("palette.description.search")}
          </DialogPrimitive.Description>
          <Command filter={paletteFilter} className="rounded-none! p-0">
            <div className="flex items-center gap-2 border-b px-4">
              <Search aria-hidden className="size-4 text-muted-foreground" />
              <CommandPrimitive.Input
                value={search}
                onValueChange={setSearch}
                placeholder={
                  actionsOnly
                    ? t("palette.placeholder.actions")
                    : coworkOnly
                      ? t("cowork.find")
                      : t("palette.placeholder.search")
                }
                className="h-12 w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground focus-visible:ring-0"
              />
            </div>
            <CommandList className="max-h-80 p-1.5">
              <CommandEmpty>
                {actionsOnly && actions.length === 0
                  ? t("palette.empty.noActions")
                  : searching
                    ? t("palette.empty.searching")
                    : t("palette.empty.nothing")}
              </CommandEmpty>
              {org !== null &&
                mine.map(
                  ({ list, heading, icon: Icon, rows }) =>
                    rows.length > 0 && (
                      <CommandGroup key={list} heading={t(heading)}>
                        {rows.map((row) => (
                          <CommandItem
                            key={row.id}
                            value={`mine ${list} ${row.id}`}
                            keywords={[t(heading)]}
                            onSelect={() =>
                              run(() => router.push(coworkHref(org, row.id)))
                            }
                          >
                            <Icon />
                            <span className="min-w-0 flex-1 truncate">
                              {row.title || t("cowork.w.untitled")}
                            </span>
                            {row.at && (
                              <span className="text-xs text-muted-foreground">
                                {whenSaid(list, row.at, locale)}
                              </span>
                            )}
                          </CommandItem>
                        ))}
                      </CommandGroup>
                    ),
                )}
              {!coworkOnly && actions.length > 0 && (
                <CommandGroup heading={t("palette.group.actions")}>
                  {actions.map((action) => (
                    <CommandItem
                      key={action.id}
                      value={`action ${action.id}`}
                      keywords={[action.label]}
                      onSelect={() => {
                        deferred.current = action.run;
                        onOpenChange(false);
                      }}
                      className="flex-col items-start gap-0.5"
                    >
                      <span>{action.label}</span>
                      {action.consequence && (
                        <span className="text-xs text-muted-foreground">
                          {action.consequence}
                        </span>
                      )}
                    </CommandItem>
                  ))}
                </CommandGroup>
              )}
              {org &&
                !coworkOnly &&
                found?.status === "ok" &&
                found.found.map(
                  ({ kind, objects, more }) =>
                    objects.length > 0 && (
                      <CommandGroup
                        key={kind}
                        heading={t(OBJECT_KIND[kind].heading)}
                      >
                        {objects.map((object) => (
                          <CommandItem
                            key={`${kind} ${object.identifier}`}
                            value={`${kind} ${object.identifier}`}
                            keywords={[object.name, object.identifier]}
                            onSelect={() =>
                              run(() =>
                                router.push(
                                  orgHref(
                                    org,
                                    OBJECT_KIND[kind].open(object.identifier),
                                  ),
                                ),
                              )
                            }
                          >
                            <ObjectMark kind={kind} object={object} />
                            <span className="truncate">{object.name}</span>
                            <span className="ml-auto font-mono text-xs text-muted-foreground">
                              {object.identifier}
                            </span>
                          </CommandItem>
                        ))}
                        {more > 0 && (
                          <CommandItem
                            value={`more ${kind}`}
                            // Matched by what was typed, which found
                            // them.
                            keywords={[search.trim()]}
                            onSelect={() =>
                              run(() =>
                                router.push(
                                  orgHref(org, OBJECT_KIND[kind].list),
                                ),
                              )
                            }
                            className="text-muted-foreground"
                          >
                            {t("palette.more", {
                              count: more,
                              kind: t(OBJECT_KIND[kind].heading).toLowerCase(),
                            })}
                          </CommandItem>
                        )}
                      </CommandGroup>
                    ),
                )}
              {coworkOnly &&
                search.trim() === "" &&
                cowork?.org === org &&
                org !== null &&
                cowork !== undefined && (
                  <CommandGroup heading={t("nav.cowork")}>
                    {cowork.tree
                      .filter((page) => page.id !== cowork.memory)
                      .map((page) => {
                        const Icon = TYPE_ICON[page.kind];
                        return (
                          <CommandItem
                            key={page.id}
                            value={`cowork ${page.id}`}
                            onSelect={() =>
                              run(() => router.push(coworkHref(org, page.id)))
                            }
                          >
                            <Icon />
                            <span className="truncate">
                              {page.title || t("cowork.w.untitled")}
                            </span>
                          </CommandItem>
                        );
                      })}
                  </CommandGroup>
                )}
              {org &&
                found?.status === "ok" &&
                found.cowork.pages.length > 0 && (
                  <CommandGroup heading={t("nav.cowork")}>
                    {found.cowork.pages.map((node) => {
                      const Icon = TYPE_ICON[node.kind];
                      return (
                        <CommandItem
                          key={`cowork ${node.id}`}
                          value={`cowork ${node.id}`}
                          // A body can hold what was typed where the
                          // name does not, so the query itself matches.
                          keywords={[node.title, search.trim()]}
                          onSelect={() =>
                            run(() => router.push(coworkHref(org, node.id)))
                          }
                        >
                          <Icon />
                          <span className="truncate">
                            {node.title || t("cowork.w.untitled")}
                          </span>
                          <span className="ml-auto text-xs text-muted-foreground">
                            {t(`cowork.type.${node.kind}`)}
                          </span>
                        </CommandItem>
                      );
                    })}
                    {found.cowork.more > 0 && (
                      <CommandItem
                        value="more cowork"
                        keywords={[search.trim()]}
                        onSelect={() => run(() => router.push(coworkHref(org)))}
                        className="text-muted-foreground"
                      >
                        {t("palette.more", {
                          count: found.cowork.more,
                          kind: t("nav.cowork"),
                        })}
                      </CommandItem>
                    )}
                  </CommandGroup>
                )}
              {found?.status === "unanswered" && (
                <p
                  role="status"
                  className="px-2 py-1.5 text-sm text-muted-foreground"
                >
                  {t("palette.unanswered")}
                </p>
              )}
              {all &&
                org &&
                groups.map(
                  ({ heading, entries }) =>
                    entries.length > 0 && (
                      <CommandGroup key={heading} heading={t(heading)}>
                        {entries.map((entry) => (
                          <CommandItem
                            key={entry.segment}
                            value={`section ${entry.segment}`}
                            // The address is a name too: "audit" finds
                            // the Access log it opens.
                            keywords={[
                              t(entry.label),
                              entry.segment,
                              ...(heading === "shell.console"
                                ? [t("shell.console")]
                                : []),
                              ...(SECTION_TERMS[entry.segment]
                                ? t(SECTION_TERMS[entry.segment]).split(" ")
                                : []),
                            ]}
                            onSelect={() => run(() => router.push(entry.href))}
                          >
                            <entry.icon />
                            {t(entry.label)}
                          </CommandItem>
                        ))}
                        {heading === "palette.group.goTo" && (
                          <>
                            {sections.some(
                              (entry) => entry.segment === "cowork",
                            ) && (
                              <CommandItem
                                value="section cowork trash"
                                keywords={[
                                  t("cowork.w.trash"),
                                  t("nav.cowork"),
                                  "trash",
                                ]}
                                onSelect={() =>
                                  run(() =>
                                    router.push(`${coworkHref(org)}/trash`),
                                  )
                                }
                              >
                                <Trash2 />
                                {t("cowork.w.trash")}
                              </CommandItem>
                            )}
                            {cowork?.org === org &&
                              cowork.folders &&
                              cowork.mayWrite && (
                                <CommandItem
                                  value="section cowork folder"
                                  keywords={[
                                    t("cowork.w.newFolder"),
                                    t("nav.cowork"),
                                  ]}
                                  onSelect={() => run(() => void create(true))}
                                >
                                  <Archive />
                                  {t("cowork.w.newFolder")}
                                </CommandItem>
                              )}
                            {cowork?.org === org && cowork.memory && (
                              <CommandItem
                                value="section cowork memory"
                                keywords={[t("cowork.memory"), t("nav.cowork")]}
                                onSelect={() =>
                                  run(() =>
                                    router.push(coworkHref(org, cowork.memory)),
                                  )
                                }
                              >
                                <Brain />
                                {t("cowork.memory")}
                              </CommandItem>
                            )}
                          </>
                        )}
                      </CommandGroup>
                    ),
                )}
              {all && (
                <CommandGroup heading={t("palette.group.organizations")}>
                  {(orgs ?? []).map((candidate) => (
                    <CommandItem
                      key={candidate.slug}
                      value={`org ${candidate.slug}`}
                      keywords={[candidate.name, candidate.slug]}
                      onSelect={() =>
                        run(() => router.push(orgHref(candidate.slug, "")))
                      }
                    >
                      <Building2 />
                      {candidate.name}
                    </CommandItem>
                  ))}
                  <CommandItem
                    value="org-new"
                    keywords={[t("nav.newOrganization")]}
                    onSelect={() => run(() => router.push("/console/orgs/new"))}
                  >
                    <Plus />
                    {t("nav.newOrganization")}
                  </CommandItem>
                </CommandGroup>
              )}
              {all && (
                <CommandGroup heading={t("palette.group.theme")}>
                  <CommandItem
                    value="theme-system"
                    keywords={[t("palette.theme.system")]}
                    onSelect={() => run(() => setTheme("system"))}
                  >
                    <Monitor />
                    {t("palette.theme.system")}
                  </CommandItem>
                  <CommandItem
                    value="theme-light"
                    keywords={[t("palette.theme.light")]}
                    onSelect={() => run(() => setTheme("light"))}
                  >
                    <Sun />
                    {t("palette.theme.light")}
                  </CommandItem>
                  <CommandItem
                    value="theme-dark"
                    keywords={[t("palette.theme.dark")]}
                    onSelect={() => run(() => setTheme("dark"))}
                  >
                    <Moon />
                    {t("palette.theme.dark")}
                  </CommandItem>
                </CommandGroup>
              )}
            </CommandList>
            <div className="flex items-center gap-4 border-t px-4 py-2 text-xs text-muted-foreground">
              <span className="flex items-center gap-1.5">
                <Kbd>↵</Kbd> {t("palette.hint.open")}
              </span>
              <span className="flex items-center gap-1.5">
                <Kbd>↑</Kbd>
                <Kbd>↓</Kbd> {t("palette.hint.move")}
              </span>
              <span className="flex items-center gap-1.5">
                <Kbd>esc</Kbd> {t("palette.hint.close")}
              </span>
            </div>
          </Command>
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}
