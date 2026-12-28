"use client";

import { FilePage } from "@garam/design/cowork/files/file-page.tsx";
import { Blocks } from "@garam/design/cowork/blocks/blocks.tsx";
import { Collection } from "@garam/design/cowork/collection/collection.tsx";
import { fromMarkdown } from "@garam/design/cowork/editor/markdown.ts";
import { CoworkProvider } from "@garam/design/cowork/env/env.tsx";
import { History } from "@garam/design/cowork/history/history.tsx";
import { useVersions } from "@garam/design/cowork/history/use-versions.ts";
import { LeaveDialog } from "@garam/design/cowork/page/leave-dialog.tsx";
import type { MoreItem } from "@garam/design/cowork/page/more.ts";
import {
  type PageActions,
  PageView,
} from "@garam/design/cowork/page/page-view.tsx";
import {
  holdsUnkept,
  NotSaved,
  usePage,
} from "@garam/design/cowork/page/use-page.ts";
import { Palette } from "@garam/design/cowork/palette/palette.tsx";
import type {
  Block,
  Kind,
  Page,
  PropDef,
  Value,
  Version,
  ViewType,
  ViewSort,
} from "@garam/design/cowork/port/model.ts";
import type { Days } from "@garam/design/cowork/port/port.ts";
import { useShownSort } from "@garam/design/cowork/collection/use-shown-sort.ts";
import { canEdit, holdsFolder } from "@garam/design/cowork/tree/tree.ts";
import { Refusal } from "@garam/design/components/refusal";
import { SkillsProvider } from "@garam/design/skills/env.tsx";
import { SkillPageLine } from "@garam/design/skills/page-line.tsx";
import { useRouter } from "next/navigation";
import {
  useCallback,
  useEffect,
  useEffectEvent,
  useMemo,
  useRef,
  useState,
} from "react";

import { CopyField } from "@/components/copy-field";
import { Markdown } from "@garam/design/components/markdown";
import {
  isBuiltin,
  readProps,
  readTree,
  UNTOUCHED_VIEW,
  withBuiltins,
  type Builtin,
  type WebCoworkPort,
  type WirePage,
  type WireSheet,
  commentMethods,
} from "@/features/orgs/actions";
import type {
  CoworkPerson,
  CoworkRoomMessage,
  CoworkSharing,
  CoworkTeam,
} from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import { favoritesOf, useCoworkMenu } from "./menu";
import { useAskedTitle } from "./new-page";
import { forgetScreens } from "../remembered";
import { UnreadLine } from "../unread-line";
import { useLater } from "../use-later";
import { useShellCowork } from "./report";
import { accessOf, holderOf, type OwnAccess, useOwnAccess } from "./access";
import { CanvasSection } from "./canvas-editor";
import { CanvasView } from "./canvas-view";
import { useAddressedHistory, useAddressedView } from "./address";
import { ClosedPage } from "./closed-page";
import { useCommentEnv, useGoToComment, useOpenAt } from "./comment-env";
import { useCoworkEnv, useFormatWords } from "./env";
import { ExportDialog } from "./export-menu";
import { createItemWrites } from "./item-writes";
import { useFiles, usePort } from "./ports";
import { RoomMessages } from "./room-messages";
import { ViewActions } from "./view-actions";
import { trashPage } from "./trash-page";
import { mayBeFolder } from "./folders";
import { nothingIn } from "./nothing-in";
import { useSavedTemplates } from "./use-saved-templates";
import { sortStore } from "./sort-store";
import { wideStore } from "./wide-store";
import { layoutStore } from "./layout-store";
import { startOf } from "./peek";
import { holdOpenPage } from "./open-page";
import { withoutFiles } from "./without-files";
import { useWebTasks } from "../tasks/task-env";
import { withoutTasks } from "../tasks/without-tasks";
import { CoworkPageSkeleton } from "../page-skeletons";
import { coworkHref, TYPE_ICON } from "./links";
import { skillsPort, useSkills, useSkillsEnv } from "../skills/skills-port";
import { notify, notifyFailure } from "./toasts";
import { IntentLink } from "../intent-link";

export interface CoworkScreenProps {
  org: string;
  /** The page on screen, with its body. */
  page: WirePage;
  /**
   * Every page of the tree, without bodies. It may still be on its way,
   * and is null where it could not be read.
   */
  tree: WirePage[] | Promise<WirePage[] | null>;
  /** The pages of it already read, drawn until it arrives. */
  near?: WirePage[];
  people: CoworkPerson[];
  teams: CoworkTeam[] | Promise<CoworkTeam[]>;
  timeZone: string;
  mayWrite: boolean;
  /** Whether the server serves conversations (ADR-0379). */
  commentsServed: boolean;
  /** A comment the address names, to open the page at. */
  comment?: string;
  /** The reads beside the page may still be on their way. */
  sharing: CoworkSharing | null | Promise<CoworkSharing | null>;
  /** A chat room's messages; null where they could not be read. */
  messages: CoworkRoomMessage[] | null;
  backlinks: WirePage[] | Promise<WirePage[]>;
  pinned: boolean | Promise<boolean>;
  /** Whether the server holds tasks (ADR-0377). */
  tasks: boolean;
}

type ListedView = Exclude<ViewType, "list">;

/** Another writer changed the views a template put first. */
class ViewsChanged extends Error {}

/** The sheet with the layout's view first, made where there is none. */
function withView(
  sheet: WireSheet,
  layout: ListedView,
  name: string,
  change: { groupBy?: string; dateBy?: string } = {},
): WireSheet {
  const found = sheet.views.find((v) => v.layout === layout);
  const view = {
    name,
    layout,
    filter: [],
    sort: [],
    ...found,
    // An untouched table says nothing, so one chosen takes an ID of its
    // own.
    id:
      found && found.id !== UNTOUCHED_VIEW
        ? found.id
        : `${layout}-${Date.now().toString(36)}`,
  };
  // A board is grouped by something and a calendar placed by a date.
  const needs =
    layout === "board" && !view.groupBy
      ? { groupBy: "status" }
      : layout === "calendar" && !view.dateBy
        ? { dateBy: "when" }
        : {};
  return {
    ...sheet,
    views: [
      { ...view, ...needs, ...change },
      ...sheet.views.filter((v) => v !== found),
    ],
  };
}

// The server keeps the ID a sheet's property and option are sent with.
const newId = () => crypto.randomUUID().replaceAll("-", "").slice(0, 16);

const NO_TEAMS: CoworkTeam[] = [];
const NO_PAGES: WirePage[] = [];

const said = (error: unknown) =>
  error instanceof Error ? error.message : String(error);

function KindIcon({ kind }: { kind: WirePage["kind"] }) {
  const Icon = TYPE_ICON[kind];
  return <Icon aria-hidden className="size-4 shrink-0" />;
}

/**
 * One page of the Cowork: the shared screens over the console's port
 * (ADR-0370), with what only the web has beside them: the favourite,
 * the export, the public link's address and what links it.
 */
export function CoworkScreen(props: CoworkScreenProps) {
  const { org, timeZone } = props;
  const [read, pending] = useLater(props.tree, null);
  const tree = read ?? props.near ?? NO_PAGES;
  const treeUnread = !pending && read === null;
  const user = props.people.find((p) => p.you)?.id ?? "";
  const port = usePort(user, org);
  const files = useFiles(org, port);
  const page = useMemo(
    () => ({
      findPages: async (query: string) => {
        const found = await port.findPages!(query);
        if (!props.tasks) return found;
        const pickable = withoutTasks(readTree(tree, timeZone));
        return found.filter(
          (one) => !tree.some((w) => w.id === one.id) || pickable[one.id],
        );
      },
      titleOf: (id: string) => tree.find((w) => w.id === id)?.title,
    }),
    [port, tree, timeZone, props.tasks],
  );
  const id = props.page.id;
  const [openAt, openComment] = useOpenAt(props.comment);
  const goToComment = useGoToComment({ org, page: id }, openComment);
  const formatWords = useFormatWords();
  const marks = useMemo(
    () => ({
      t: formatWords,
      // A task is left out wherever a page is picked.
      findPages: (query: string) => {
        const pickable = props.tasks && withoutTasks(readTree(tree, timeZone));
        return tree
          .filter((w) => !pickable || pickable[w.id])
          .filter((w) => w.title.toLowerCase().includes(query.toLowerCase()))
          .sort((a, b) => Date.parse(b.changedAt) - Date.parse(a.changedAt))
          .slice(0, 5)
          .map((w) => ({ id: w.id, title: w.title }));
      },
    }),
    [formatWords, tree, timeZone, props.tasks],
  );
  const person = props.people.find((p) => p.you)?.id;
  const commentPort = useMemo(
    () => ({ ...port, ...commentMethods({ org }, person) }),
    [port, org, person],
  );
  const comments = useCommentEnv(
    props.commentsServed ? commentPort : undefined,
    goToComment,
  );
  const tasks = useWebTasks(org, person ?? "", props.tasks ? port : undefined);
  const extra = useMemo(
    () => ({
      ...tasks,
      marks,
      comments,
      signedIn: person ? { person, org } : undefined,
      files,
    }),
    [tasks, marks, comments, person, org, files],
  );
  const [teams] = useLater(props.teams, NO_TEAMS);
  const env = useCoworkEnv(props.people, teams, page, extra);
  return (
    <CoworkProvider env={env}>
      <Screen
        {...props}
        tree={tree}
        treeUnread={treeUnread}
        port={port}
        viewer={env.viewer}
        openAt={openAt}
      />
    </CoworkProvider>
  );
}

function Screen({
  org,
  page: opened,
  tree: wires,
  treeUnread,
  people,
  timeZone,
  mayWrite,
  sharing: sharingRead,
  commentsServed,
  messages,
  backlinks: backlinksRead,
  pinned: pinnedRead,
  tasks,
  port,
  viewer,
  openAt,
}: Omit<CoworkScreenProps, "tree" | "near"> & {
  tree: WirePage[];
  treeUnread: boolean;
  port: WebCoworkPort;
  viewer: string;
  openAt?: { comment: string };
}) {
  const t = useTranslator();
  const router = useRouter();
  const hydrated = useHydrated();
  const id = opened.id;
  const writes = useMemo(() => createItemWrites(port), [port]);
  const [sharing, sharingPending] = useLater(sharingRead, null);
  const [backlinks] = useLater(backlinksRead, NO_PAGES);
  const [pinned] = useLater(pinnedRead, false);
  // Before the page is opened: the opening is answered from what the
  // server drew, or from what this tab read since. A page with writing
  // that is not kept is read anew, to put that writing onto.
  useState(() => {
    if (holdsUnkept(port, id)) return;
    port.recall(opened);
    if (sharing) port.seedSharing(id, sharing);
  });
  const live = usePage(port, id);
  // The shared hook takes the role once an opening; what the port read
  // last says it now.
  const held = useMemo(
    () => (live.page ? port.wire(id) : undefined),
    [port, id, live.page],
  );
  // A canvas is drawn, and written over, from one reading of it.
  const written = useMemo(
    () => (live.page ? port.written(id) : undefined),
    [port, id, live.page],
  );
  const readShares = useEffectEvent(
    () => void live.readShares().catch(() => {}),
  );
  const paged = live.page !== null;
  useEffect(() => {
    if (!sharing || !paged) return;
    port.seedSharing(id, sharing);
    readShares();
  }, [port, id, sharing, paged]);
  // A page this tab may no longer read is remembered by no screen.
  const refusedAt = (live.fault as (Error & { status?: number }) | null)
    ?.status;
  useEffect(() => {
    if (refusedAt !== 403 && refusedAt !== 404) return;
    forgetScreens();
    router.refresh();
  }, [refusedAt, router]);
  const tree = useMemo(() => readTree(wires, timeZone), [wires, timeZone]);
  const byId = useMemo(() => new Map(wires.map((w) => [w.id, w])), [wires]);

  // What the pages inside are read again after.
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  const [items, setItems] = useState<Page[]>([]);
  const [days, setDays] = useState<Days>();
  const [columns, setColumns] = useState<string[]>();
  const history = useAddressedHistory();
  const [exporting, setExporting] = useState(false);
  const [preview, setPreview] = useState<Version | null>(null);
  // The page whose pages are being searched.
  const [finding, setFinding] = useState<string>();
  const [picking, setPicking] = useState<{
    done: (picked: string | { title: string }) => void;
  }>();
  const titleRef = useRef<HTMLDivElement>(null);
  useAskedTitle(opened.id, () => titleRef.current?.focus());
  const pins = useShellCowork()?.pins;
  const { menu, change: changeMenu } = useCoworkMenu(org);
  const favorites = favoritesOf(menu, pins ?? []);
  // What the page was read with, until the menu or the pins are here.
  const favorite =
    menu?.favorites || pins ? favorites.includes(opened.id) : pinned;
  const focusBack = useRef<() => void>(() => {});

  const run = useCallback(
    async <T,>(work: () => Promise<T>): Promise<T | undefined> => {
      try {
        return await work();
      } catch (error) {
        notifyFailure(said(error));
        return undefined;
      }
    },
    [],
  );

  const versions = useVersions(port, id, history.open, notify, live.adopt);

  const sharingWrites = useSharingWrites(
    port,
    id,
    sharing,
    viewer,
    notifyFailure,
  );
  // A page with no access of its own takes it from one above, whose
  // grants the share window draws.
  const inherits =
    !sharingWrites.access.share && !sharingWrites.access.restricted;
  const own = useOwnAccess(
    port,
    inherits && !sharingPending
      ? holderOf(wires, live.page ? live.page.parent : opened.parent)
      : undefined,
    wires,
  );

  // A skill's page: one under the skills' page, or one applied before,
  // wherever it was moved since.
  const skills = useSkills(org);
  const skillsEnv = useSkillsEnv();
  const skillPage =
    !!skills.data &&
    (wires.find((w) => w.id === live.page?.parent)?.reserved === "skills" ||
      skills.data.items.some((one) => one.id === id));
  const { view, picked, showView } = useAddressedView(live.page);
  // A saved template is offered on a blank page where the page made of it
  // can be: under the parent it has, or at the top. A template offers
  // none, since it would take the new template's place.
  const above = live.page?.parent ? byId.get(live.page.parent) : undefined;
  const shownWire = port.wire(id) ?? opened;
  const saved = useSavedTemplates(
    port,
    !!live.page &&
      (live.page.parent ? !!above && canEdit(above.access.role) : mayWrite) &&
      canEdit(shownWire.access.role) &&
      shownWire.kind === "page" &&
      !shownWire.sheet.asTemplate &&
      !live.page.trashed &&
      live.page.blocks.every(
        (b) => b.type === "hidden" || (b.type === "p" && b.text === ""),
      ),
  );
  const current: Page | null = live.page && {
    ...live.page,
    collection: live.page.collection || picked,
    order: tree[id]?.order ?? 0,
    columns,
    ...sharingWrites.access,
    restrictedBy: sharing?.listedAbove,
    publicLink: Boolean(sharing?.publication),
  };

  // A folder shows what it holds, though that be nothing.
  const holds =
    current !== null &&
    (current.folder ||
      current.collection ||
      wires.some((w) => w.parent === id));
  // The tree leaves out files and what is under them, so only its list
  // tells whether anything holds any, whatever kind it is.
  const reads = current !== null;
  const gathers = holds || items.length > 0;
  // What this browser kept is read once the server's markup is taken up.
  const sorts = useMemo(() => sortStore(org), [org]);
  const { sort: order, sortBy } = useShownSort(
    id,
    hydrated ? sorts : undefined,
  );
  // An order is picked for a folder (ADR-0388 decision 7): a page that
  // is one no more is in its pages' own order.
  const folder = Boolean(current?.folder);
  const sort = useMemo<ViewSort>(
    () =>
      folder ? { by: order.by, desc: order.desc } : { by: "order" as const },
    [folder, order.by, order.desc],
  );
  // A person the server did not name keeps no width, which the next one
  // at this browser would otherwise read by.
  const widths = useMemo(
    () => (viewer ? wideStore(viewer, org) : undefined),
    [viewer, org],
  );
  const layouts = useMemo(
    () => (viewer ? layoutStore(viewer, org) : undefined),
    [viewer, org],
  );
  // The tree copies the open page only once its words are kept.
  const { leave } = live;
  useEffect(() => holdOpenPage(id, leave), [id, leave]);
  // How many answers of a long list are drawn: one until the person
  // asks for more, and one again of another list.
  const list = `${id} ${view} ${sort.by} ${sort.desc}`;
  const [asked, setAsked] = useState({ list, answers: 1 });
  const answers = asked.list === list ? asked.answers : 1;
  const [unread, setUnread] = useState(false);
  // What the rows on screen were read by.
  const [drawn, setDrawn] = useState("");
  const read = useRef<{ list: string; sort: ViewSort; answers: number }>(null);
  // Rows of one order never stay under the name of another: a read that
  // failed puts back the order of the rows drawn.
  const unreadable = useEffectEvent((error: unknown) => {
    const last = read.current;
    if (
      folder &&
      last &&
      (last.sort.by !== sort.by || last.sort.desc !== sort.desc)
    ) {
      sortBy(last.sort);
      setAsked({ list: last.list, answers: last.answers });
      notifyFailure(t("cowork.sortFailed"));
      return;
    }
    // The next press of "more" asks for this answer again.
    if (last?.list === list) setAsked({ list, answers: last.answers });
    notifyFailure(said(error));
  });
  useEffect(() => {
    if (!hydrated || !reads || !view) return;
    let going = true;
    const readRows = async () => {
      const found: Page[] = [];
      let after: string | undefined;
      for (let answer = 0; answer < answers; answer++) {
        const part = await port.queryView(id, view, { days, sort, after });
        found.push(...part.pages);
        after = part.next;
        if (after === undefined) break;
      }
      return { found, after };
    };
    readRows().then(
      ({ found, after }) => {
        if (!going) return;
        read.current = { list, sort, answers };
        setDrawn(`${list} ${answers}`);
        setUnread(after !== undefined);
        // A title still on its way stays over the one just read.
        setItems(
          found.map((item) => ({
            ...item,
            title: writes.pendingTitle(item.id) ?? item.title,
          })),
        );
      },
      (error: unknown) => {
        if (going) unreadable(error);
      },
    );
    return () => {
      going = false;
    };
    // `wires` changes where a write anywhere in the tree was kept.
  }, [
    port,
    writes,
    id,
    view,
    days,
    sort,
    answers,
    list,
    hydrated,
    reads,
    tick,
    wires,
  ]);

  if (live.fault) {
    const { status } = live.fault as Error & { status?: number };
    return status === 403 || status === 404 ? (
      <ClosedPage port={port} id={id} />
    ) : (
      <Refusal>{live.fault.message}</Refusal>
    );
  }
  if (!current) {
    return <CoworkPageSkeleton />;
  }

  const pages: Record<string, Page> = { ...tree };
  for (const item of items) {
    pages[item.id] = { ...item, order: tree[item.id]?.order ?? item.order };
  }
  for (const [of, access] of Object.entries(own)) {
    if (pages[of]) pages[of] = { ...pages[of], ...access };
  }
  pages[id] = current;
  // A task is left out wherever a page is picked.
  const choices = withoutFiles(tasks ? withoutTasks(pages) : pages);

  // A list written over one that was not read would drop whom it named,
  // so sharing waits for every page the access here comes from.
  const accessRead = () => {
    if (!sharing) return false;
    if (sharingWrites.access.share || sharingWrites.access.restricted) {
      return true;
    }
    for (let at = current.parent; at; at = pages[at]?.parent ?? null) {
      const wire = byId.get(at);
      if (!wire) return false;
      if (wire.access.own) return own[at] !== undefined;
    }
    return true;
  };

  const parent = current.parent;
  const parentWire = parent ? byId.get(parent) : undefined;
  const name = (prop: Builtin) => t(`cowork.prop.${prop}`);
  const usedBy = (wire: WirePage | undefined, prop: string) =>
    wire?.sheet.views.some((v) => v.groupBy === prop || v.dateBy === prop) ??
    false;
  const sheet = withBuiltins(
    parentWire ? readProps(parentWire.sheet) : [],
    (prop) =>
      current.values[prop] !== undefined ||
      usedBy(parentWire, prop) ||
      (parent !== null && prop !== "when"),
    name,
  );
  const ownWire = port.wire(id) ?? opened;
  const collected: Page = {
    ...current,
    sheet: withBuiltins(
      current.sheet,
      (prop) =>
        prop !== "when" ||
        usedBy(ownWire, prop) ||
        items.some((x) => x.values[prop] !== undefined),
      name,
    ),
  };

  const titleOf = (of: string) => pages[of]?.title || t("cowork.w.untitled");
  const go = (to: string) =>
    void live.leave(() => router.push(coworkHref(org, to)));
  const childrenOfPage = (of: string | null) =>
    Object.values(pages)
      .filter((p) => p.parent === of && !p.trashed)
      .sort((a, b) => a.order - b.order);

  /** Changes what a page says of its children. */
  const onSheet = (of: string, change: (s: WireSheet) => WireSheet) =>
    run(async () => {
      const next = await port.changeSheet(of, change);
      if (of === id) live.adopt(next);
      reload();
      return next;
    });

  const setView = (of: ViewType) => {
    // A sheet keeps no list view: a page with no view opens as one.
    if (of === "list") {
      notifyFailure(t("cowork.noListDefault"));
      return;
    }
    void onSheet(id, (s) => withView(s, of, t(`cowork.w.view.${of}`)));
  };

  const setValue = (of: string, prop: string, value: Value | null) =>
    void run(async () => {
      const next = await writes.values(of, { [prop]: value });
      if (of === id) live.adopt(next);
      reload();
    });

  // A sheet keeps what a page gives the pages inside it and what is its
  // own apart.
  type List = "properties" | "ownProperties";
  const listed =
    (
      list: List,
      change: (defs: WireSheet["properties"]) => WireSheet["properties"] = (
        defs,
      ) => defs,
    ) =>
    (s: WireSheet): WireSheet => ({
      ...s,
      [list]: change(s[list] ?? []),
    });

  const addOption = async (
    of: string | null,
    prop: string,
    option: string,
    list: List = "properties",
  ) => {
    if (!of || isBuiltin(prop)) {
      notifyFailure(t("cowork.builtin"));
      return "";
    }
    const made = { id: newId(), name: option, color: "gray" as const };
    const kept = await onSheet(
      of,
      listed(list, (defs) =>
        defs.map((p) =>
          p.id === prop ? { ...p, options: [...(p.options ?? []), made] } : p,
        ),
      ),
    );
    return kept ? made.id : "";
  };

  const addProp = async (
    of: string,
    prop: string,
    kind: Kind,
    list: List = "properties",
  ) => {
    const made: PropDef = {
      id: newId(),
      name: prop,
      kind,
      // A select is kept only with a value to take.
      ...(kind === "select" && {
        options: [{ id: newId(), name: t("cowork.firstOption") }],
      }),
    };
    try {
      const next = await port.changeSheet(
        of,
        listed(list, (defs) => [
          ...defs,
          {
            ...made,
            kind,
            options: made.options?.map((o) => ({
              ...o,
              color: "gray" as const,
            })),
          },
        ]),
      );
      if (of === id) live.adopt(next);
    } catch (error) {
      notifyFailure(said(error));
      throw error;
    }
    reload();
    return made;
  };

  const changeProp = (
    of: string | null,
    prop: string,
    change: (defs: WireSheet["properties"]) => WireSheet["properties"],
    list: List = "properties",
  ) => {
    if (!of || isBuiltin(prop)) {
      notifyFailure(t("cowork.builtin"));
      return;
    }
    void onSheet(of, listed(list, change));
  };
  const renameProp = (
    of: string | null,
    prop: string,
    to: string,
    list?: List,
  ) =>
    changeProp(
      of,
      prop,
      (defs) => defs.map((p) => (p.id === prop ? { ...p, name: to } : p)),
      list,
    );
  const removeProp = (of: string | null, prop: string, list?: List) =>
    changeProp(of, prop, (defs) => defs.filter((p) => p.id !== prop), list);
  // Where the page shown holds a property: its own list, where nothing
  // above it defines the ID, else what its parent gives it.
  const listOf = (prop: string): [string | null, List] =>
    !parentWire?.sheet.properties.some((p) => p.id === prop) &&
    current.own?.some((p) => p.id === prop)
      ? [id, "ownProperties"]
      : [parent, "properties"];

  /** Makes a page inside `of`, after the last one there. */
  const createIn = async (of: string | null, title = "") => {
    const made = await port.createPage(of, childrenOfPage(of).at(-1)?.id);
    if (title) await port.changePage(made.id, { title }, made.version);
    reload();
    return made.id;
  };

  const trash = () =>
    void trashPage({
      port,
      org,
      t,
      router,
      id,
      name: titleOf(id),
      parent,
      open: id,
    });
  const duplicate = () =>
    void run(async () => {
      const made = await port.duplicatePage(
        id,
        t("cowork.copyOf", { name: titleOf(id) }),
        current.blocks,
      );
      go(made.id);
    });

  // What was typed is kept before the server copies the page.
  const saveTemplate = () =>
    void run(() =>
      unsaved(async () => {
        await live.afterSaves(async () => {
          await port.saveTemplate(id);
          return port.getPage(id);
        });
        notify(t("cowork.template.saved"));
      }),
    );
  const newTemplate = () =>
    void run(() =>
      unsaved(async () => {
        let made = "";
        await live.afterSaves(async () => {
          made = (await port.saveTemplate(id)).id;
          return port.getPage(id);
        });
        go(made);
      }),
    );
  // An export is drawn from the server's copy of the page.
  const beforeExport = () =>
    unsaved(() => live.afterSaves(() => port.getPage(id)));
  // A page of its own is made from the template, in one write that tells
  // nobody it names. The blank one it was picked on goes where nothing at
  // all is in it; the new one opens whether or not it did.
  const startFrom = (of: string) =>
    void run(async () => {
      const made = await port.startTemplate(of, parent, id);
      const narrowed = !sharing || sharing.listedOnly || sharing.publication;
      if (
        !narrowed &&
        !current.title.trim() &&
        (await nothingIn(port, id, commentsServed))
      ) {
        await port.trashPage(id).catch(() => undefined);
        reload();
      }
      go(made.id);
    });

  const template = parentWire?.sheet.template;
  // Saving copies the page into a template of its own, so whoever may
  // make a top page may save any page they read, but for the server's own
  // pages and the trash (ADR-0436).
  const copies =
    mayWrite &&
    ownWire.kind === "page" &&
    !ownWire.reserved &&
    !current.trashed;

  /** Says what was typed is not kept in the screens' own words. */
  const unsaved = async (work: () => Promise<unknown>) => {
    try {
      await work();
    } catch (error) {
      if (!(error instanceof NotSaved)) throw error;
      throw new Error(t("cowork.w.templateUnsaved"));
    }
  };

  // What a template that gathers the pages inside asks of this one: its
  // layout put first, and what puts the views back, which leaves views
  // changed again since alone. Both wait for what was typed to be kept,
  // since a view is written over the page's version too.
  const gather: NonNullable<PageActions["starts"]>["gather"] = async (
    make,
    layout,
  ) => {
    let before: WireSheet["views"] = [];
    let wrote = "";
    const changeViews = (
      change: (s: WireSheet) => WireSheet,
      follow?: typeof make,
    ) =>
      live.afterSaves(async () => {
        const next = await port.changeSheet(id, change);
        wrote = JSON.stringify(port.wire(id)?.sheet);
        reload();
        return next;
      }, follow);
    await changeViews((s) => {
      before = s.views;
      return withView(s, layout, t(`cowork.w.view.${layout}`));
    }, make);
    const made = wrote;
    const putBack = () =>
      unsaved(async () => {
        try {
          // Compared with the sheet as it is read to be written over.
          await changeViews((s) => {
            if (JSON.stringify(s) !== made) throw new ViewsChanged();
            return { ...s, views: before };
          });
        } catch (error) {
          if (!(error instanceof ViewsChanged)) throw error;
        }
      });
    return () => void run(putBack);
  };

  // A page that is a folder shows what it holds (ADR-0439), so this is
  // gathering with the sheet's mark in place of a view.
  const toFolder: NonNullable<PageActions["starts"]>["folder"] = async (
    make,
  ) => {
    const mark = (on: boolean) => async () => {
      const next = await port.setFolder!(id, on);
      reload();
      return next;
    };
    try {
      await live.afterSaves(mark(true), make);
    } catch (error) {
      if ((error as { code?: string }).code !== "cowork.folder_unknown") {
        throw error;
      }
      throw new Error(t("cowork.noFolders"));
    }
    return () => void run(() => unsaved(() => live.afterSaves(mark(false))));
  };

  // A canvas, a file and a chat room are not written in lines, and only
  // a page is shared (ADR-0299).
  const lined = ownWire.kind === "page";

  const body = (blocks: Block[], readOnly: boolean) => {
    if (ownWire.kind === "chat_room") {
      const written = ownWire.body ?? opened.body;
      return (
        <div className="flex flex-col gap-6">
          {written && (
            <Markdown copyLabel={t("shared.copyCode")} text={written} />
          )}
          <RoomMessages
            messages={messages}
            people={people}
            timeZone={timeZone}
          />
        </div>
      );
    }
    if (ownWire.kind === "canvas") {
      const { body: content, version } = written ?? {
        body: opened.body ?? "",
        version: opened.version,
      };
      const drawn = content ? (
        <CanvasView content={content} t={t} />
      ) : (
        <p className="text-sm text-muted-foreground">{t("cowork.noBody")}</p>
      );
      return readOnly ? (
        drawn
      ) : (
        <CanvasSection
          org={org}
          id={id}
          version={version}
          content={content}
          onSaved={async () => {
            await run(async () => live.adopt(await port.getPage(id)));
          }}
        >
          {drawn}
        </CanvasSection>
      );
    }
    if (ownWire.kind === "file") {
      return (
        <FilePage page={id} version={current.version} readOnly={readOnly} />
      );
    }
    return (
      <Blocks
        page={{ ...current, blocks }}
        readOnly={readOnly}
        titleOf={(of) => pages[of]?.title}
        actions={{
          go,
          setBlocks: live.setBlocks,
          // On a page with nothing inside, the view is put there for all.
          setView: (of) => {
            showView(of);
            if (!gathers && of !== "list") setView(of);
          },
          createPage: (title) => createIn(id, title),
          pickPage: (done) => setPicking({ done }),
          focusTitle: () => titleRef.current?.focus(),
        }}
        // With no bot to ask, the / menu offers none.
        botActions={{
          bots: [],
          ask: () => {},
          takeBack: (who, since) => void versions.actions.takeBack(who, since),
          taskStart: () => undefined,
        }}
      />
    );
  };

  // With no lines of its own, the screen is not to offer a template for
  // an empty page.
  const shown: Page = lined
    ? current
    : {
        ...current,
        blocks: [{ id: "body", type: "canvas", text: "", by: current.by }],
      };

  // What the person may do to a page is that page's to say: a page may
  // be theirs to write where the organization is not (ADR-0373). A page
  // in the trash is read until it is restored.
  const role = current.trashed ? "view" : held ? held.access.role : live.role;
  const publicLink = sharing?.publication
    ? `/p/${encodeURIComponent(sharing.publication.token)}`
    : undefined;

  const pin = () => {
    // Without the pins, a first favorite would drop them all.
    if (!pins && !menu?.favorites) return;
    changeMenu({
      favorites: favorite
        ? favorites.filter((one) => one !== id)
        : [...favorites, id],
    });
  };
  const more: MoreItem[] = [];
  if (mayWrite) {
    more.push({
      id: "pin",
      label: t(favorite ? "cowork.unpin" : "cowork.pin"),
      key: "p",
      run: pin,
    });
  }
  // Listed in the Share dialog, or in the ⋯ of an unshared page.
  // Only a page has lines to send out.
  const sent: MoreItem[] = lined
    ? [
        {
          id: "export",
          label: t("cowork.export"),
          key: "e",
          run: () => setExporting(true),
        },
      ]
    : [];

  return (
    // The page takes the pane to its edges, as the prototype draws it.
    <div data-fill className="flex min-h-full flex-1 flex-col gap-3">
      {publicLink && hydrated && (
        <div className="px-6 pt-3">
          <CopyField
            label={t("cowork.publish.link")}
            value={`${window.location.origin}${publicLink}`}
          />
        </div>
      )}
      {treeUnread && (
        <UnreadLine
          className="mx-6 mt-3"
          words={t("cowork.tree.unread")}
          retry={t("cowork.w.save.retry")}
          again={() => router.refresh()}
        />
      )}
      <LeaveDialog leaving={live.leaving} />
      <PageView
        page={shown}
        notice={
          skillPage && (
            <SkillsProvider env={skillsEnv}>
              <SkillPageLine
                port={skillsPort}
                org={org}
                id={id}
                pageVersion={current.version}
              />
            </SkillsProvider>
          )
        }
        pages={pages}
        sheet={sheet}
        role={role}
        orgDefault="edit"
        owner={people.find((p) => p.owner)?.id ?? ""}
        restrictionUnread={!sharing}
        managers={{ read: () => port.managers(id), of: sharing }}
        save={live.save}
        kept={live.kept}
        unplaced={live.unplaced}
        here={[]}
        chats={0}
        chatOpen={false}
        comments={{ saved: live.saved, reread: live.reread, openAt }}
        preview={preview}
        openHistory={(restoreFocus) => {
          focusBack.current = restoreFocus;
          history.show();
        }}
        closePreview={() => setPreview(null)}
        templates={[
          ...(parentWire && template && lined
            ? [
                {
                  id: parentWire.id,
                  name: t("cowork.template.of", {
                    name: titleOf(parentWire.id),
                  }),
                  lines: fromMarkdown(template, viewer).map((b) => b.type),
                },
              ]
            : []),
          ...saved,
        ]}
        titleRef={titleRef}
        moreExtra={more}
        shareExtra={sent}
        textless={!lined}
        widths={widths}
        shareable={lined}
        actions={{
          go,
          setTitle: live.setTitle,
          // Only a page takes lines, so no template starts another kind.
          ...(lined && {
            starts: {
              write: live.write,
              gather,
              // What may be made a folder is what the tree's menu
              // offers it for.
              ...(port.setFolder &&
                mayBeFolder(ownWire) &&
                holdsFolder(pages, current.parent) && { folder: toFolder }),
            },
          }),
          // Another kind has no lines: writing any would replace what it
          // holds.
          setBlocks: (blocks) => {
            if (!lined) {
              notifyFailure(t("cowork.noLines"));
              return;
            }
            live.setBlocks(blocks);
          },
          showView,
          setValue: (prop, value) => setValue(id, prop, value),
          handTo: (bot) => setValue(id, "assignee", bot),
          addOption: (prop, option) => {
            const [of, list] = listOf(prop);
            return addOption(of, prop, option, list);
          },
          // A page with nothing above it takes the property for itself
          // alone, where the server answers it a list of its own.
          ...((parent || current.own) && {
            addProp: (prop: string, kind: Kind) =>
              run(() =>
                parent
                  ? addProp(parent, prop, kind)
                  : addProp(id, prop, kind, "ownProperties"),
              ).then((made) => !!made),
          }),
          renameProp: (prop, to) => {
            const [of, list] = listOf(prop);
            renameProp(of, prop, to, list);
          },
          removeProp: (prop) => {
            const [of, list] = listOf(prop);
            removeProp(of, prop, list);
          },
          trash,
          // A file page is not duplicated (ADR-0388).
          ...(ownWire.kind !== "file" && { duplicate }),
          ...(copies && {
            copiesTemplate: true,
            saveTemplate,
            // A template is written from nothing on a blank page, and
            // not from one that is a template already.
            ...(!ownWire.sheet.asTemplate && { newTemplate }),
          }),
          applyTemplate: (of) => {
            if (of !== parentWire?.id) return startFrom(of);
            if (template) live.setBlocks(fromMarkdown(template, viewer));
          },
          setShare: (grants, restricted) => {
            if (!accessRead()) {
              notifyFailure(t("cowork.sharingUnread"));
              return;
            }
            // No grants is "same as above", which narrows nothing.
            sharingWrites.set(grants ?? [], grants ? restricted : false);
          },
          setPublicLink: (on) =>
            void run(async () => {
              await port.publish(id, on);
              router.refresh();
            }),
          retrySave: () => void live.retry(),
          resolveSave: live.resolve,
          // The page's comments open their own list.
          toggleChat: () => {},
        }}
        body={body}
        inside={(readOnly) => (
          <Collection
            page={collected}
            view={view}
            sort={sort}
            items={items}
            counts={Object.fromEntries(
              items.map((x) => [
                x.id,
                wires.filter((w) => w.parent === x.id).length,
              ]),
            )}
            readOnly={readOnly}
            actions={{
              go,
              // A file kept in the folder is a page of it.
              kept: reload,
              find: () => setFinding(id),
              sortBy,
              layouts: hydrated ? layouts : undefined,
              // The start of a page's words, for its card: the shared
              // screen asks only of cards in sight, a few at a time.
              peek: (child) =>
                port.getPage(child).then((read) => startOf(read.blocks)),
              // The list stays one read in part while more of it is on
              // its way, and asks for nothing further until that is in.
              showMore:
                unread && drawn.startsWith(`${list} `)
                  ? () => {
                      if (drawn !== `${list} ${answers}`) return;
                      setAsked({ list, answers: answers + 1 });
                    }
                  : undefined,
              mayWrite: (of) => {
                const role = port.wire(of.id)?.access.role;
                return !!role && canEdit(role);
              },
              create: async (values) => {
                const made = await createIn(id);
                if (Object.keys(values).length > 0) {
                  await port.setPageValues(made, values);
                  reload();
                }
                return made;
              },
              showView,
              setView,
              showDays: (shownDays) =>
                setDays((was) =>
                  was?.from === shownDays.from && was.to === shownDays.to
                    ? was
                    : shownDays,
                ),
              setTitle: (of, title) => {
                const item = items.find((x) => x.id === of);
                if (!item) return;
                setItems((all) =>
                  all.map((x) => (x.id === of ? { ...x, title } : x)),
                );
                return writes.title(of, title, item.version).then(
                  () => reload(),
                  (error: unknown) => {
                    notifyFailure(said(error));
                    reload();
                    throw error;
                  },
                );
              },
              setValue,
              movePage: (of, before) => {
                // A card is placed only in the pages' own order
                // (ADR-0388 decision 7).
                if (sort.by !== "order") return;
                void run(async () => {
                  const rest = items.filter((x) => x.id !== of);
                  const at = before
                    ? rest.findIndex((x) => x.id === before)
                    : rest.length;
                  await port.movePage(of, id, rest[at - 1]?.id);
                  reload();
                });
              },
              moveProp: (prop, before) =>
                changeProp(id, prop, (defs) => {
                  const moved = defs.find((p) => p.id === prop);
                  if (!moved) return defs;
                  const rest = defs.filter((p) => p.id !== prop);
                  // The built-in columns stand first: before one of them
                  // is first of the page's own.
                  const at =
                    before && isBuiltin(before)
                      ? 0
                      : rest.findIndex((p) => p.id === before);
                  rest.splice(at < 0 ? rest.length : at, 0, moved);
                  return rest;
                }),
              addProp: (prop, kind) => addProp(id, prop, kind),
              renameProp: (prop, to) => renameProp(id, prop, to),
              removeProp: (prop) => removeProp(id, prop),
              addOption: (prop, option) => addOption(id, prop, option),
              setGroup: (prop) =>
                void onSheet(id, (s) =>
                  withView(s, "board", t("cowork.w.view.board"), {
                    groupBy: prop,
                  }),
                ),
              setDateProp: (prop) =>
                void onSheet(id, (s) =>
                  withView(s, "calendar", t("cowork.w.view.calendar"), {
                    dateBy: prop,
                  }),
                ),
              setColumns,
              handTo: (of, bot) => setValue(of, "assignee", bot),
            }}
          />
        )}
      />
      {backlinks.length > 0 && (
        <nav
          aria-label={t("cowork.backlinks")}
          className="flex flex-col gap-1 px-6 text-sm"
        >
          <h2 className="font-medium">{t("cowork.backlinks")}</h2>
          <ul>
            {backlinks.map((from) => (
              <li key={from.id}>
                <IntentLink
                  href={coworkHref(org, from.id)}
                  className="inline-flex max-w-full items-center gap-2 underline-offset-4 hover:underline"
                >
                  <KindIcon kind={from.kind} />
                  <span className="min-w-0 wrap-anywhere">
                    {from.title || t("cowork.w.untitled")}
                  </span>
                </IntentLink>
              </li>
            ))}
          </ul>
        </nav>
      )}
      <ExportDialog
        href={`${coworkHref(org, id)}/export`}
        before={beforeExport}
        open={exporting}
        close={() => setExporting(false)}
      />
      <History
        key={id}
        open={history.open}
        close={() => {
          history.close();
          setPreview(null);
        }}
        closed={() => focusBack.current()}
        preview={setPreview}
        versions={versions.versions}
        hasChildren={childrenOfPage(id).length > 0}
        actions={versions.actions}
        readOnly={!canEdit(role)}
      />
      {versions.fault && <Refusal>{versions.fault.message}</Refusal>}
      {ownWire.kind === "page" && <ViewActions showView={showView} />}
      {finding === id && (
        <Palette
          pages={pages}
          open
          picking={false}
          close={() => setFinding(undefined)}
          go={go}
          pick={() => {}}
          commands={[]}
          under={(query) => port.searchUnder!(finding, query)}
        />
      )}
      {picking && (
        <Palette
          pages={choices}
          open
          picking
          close={() => setPicking(undefined)}
          go={go}
          pick={(picked) => {
            picking.done(picked);
            setPicking(undefined);
          }}
          make={(title) => void run(() => createIn(id, title))}
          {...(canEdit(role) && {
            restore: (of: string) => void run(() => port.restorePage(of)),
          })}
          commands={[]}
        />
      )}
    </div>
  );
}

/** `now` with the change from `shown` to `next` made to it. */
function changedOnto(
  now: CoworkSharing["shares"],
  shown: NonNullable<Page["share"]>,
  next: NonNullable<Page["share"]>,
): NonNullable<Page["share"]> {
  const before = new Map(shown.map((g) => [g.who, g.role]));
  const kept = new Set(next.map((g) => g.who));
  const whole = new Map(now.map((s) => [s.recipient, s.role]));
  for (const who of before.keys()) if (!kept.has(who)) whole.delete(who);
  for (const { who, role } of next) {
    if (before.get(who) !== role) whole.set(who, role);
  }
  return [...whole].map(([who, role]) => ({ who, role }));
}

/**
 * The page's own access as the person has last set it. Each change is
 * shown at once, so the next is made over it, and sent in order; the
 * server's answer takes over once none is on its way.
 */
function useSharingWrites(
  port: WebCoworkPort,
  id: string,
  sharing: CoworkSharing | null,
  viewer: string,
  report: (message: string) => void,
) {
  const router = useRouter();
  const [chosen, setSaid] = useState<OwnAccess | null>(null);
  const [seen, setSeen] = useState(sharing);
  const [out, setOut] = useState(0);
  const tail = useRef(Promise.resolve());
  if (seen !== sharing && out === 0) {
    setSeen(sharing);
    setSaid(null);
  }
  return {
    access: chosen ?? (sharing ? accessOf(sharing) : {}),
    // `restricted` is absent where only a role or the list changed, and
    // the narrowing is then left as it is.
    set(next: NonNullable<Page["share"]>, restricted?: boolean) {
      const held =
        (chosen ?? (sharing ? accessOf(sharing) : {})).restricted ?? false;
      const holds = restricted ?? held;
      // Narrowing a page makes the server list the sharer with manage.
      // The list shown has to hold that too, or the write made over it
      // before the server is read again leaves the page no manager.
      const narrows = holds && !held;
      const shown = (chosen ?? (sharing ? accessOf(sharing) : {})).share ?? [];
      const grants =
        narrows && !next.some((g) => g.who === viewer)
          ? [...next, { who: viewer, role: "manage" as const }]
          : next;
      setSaid(
        grants.length || holds ? { share: grants, restricted: holds } : {},
      );
      setOut((n) => n + 1);
      tail.current = tail.current.then(async () => {
        try {
          // The list shown may be an old one: only what the person changed
          // in it is put onto the list as it is now. With no grants and no
          // narrowing the page takes the access above, whatever it has.
          const whole =
            restricted === false && !grants.length
              ? grants
              : changedOnto(
                  await port.sharesNow(id),
                  // Narrowing says the sharer again, whatever was shown.
                  narrows ? shown.filter((g) => g.who !== viewer) : shown,
                  grants,
                );
          await port.setSharing(id, whole, restricted);
        } catch (error) {
          report(said(error));
          setSaid(null);
        } finally {
          setOut((n) => n - 1);
          router.refresh();
        }
      });
    },
  };
}
