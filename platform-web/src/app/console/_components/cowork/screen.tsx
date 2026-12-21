"use client";

import { Blocks } from "@garam/design/cowork/blocks/blocks.tsx";
import { Collection } from "@garam/design/cowork/collection/collection.tsx";
import { FormatBubble } from "@garam/design/cowork/editor/format-bubble.tsx";
import { block } from "@garam/design/cowork/editor/blocks.ts";
import {
  fromMarkdown,
  toMarkdown,
} from "@garam/design/cowork/editor/markdown.ts";
import { CoworkProvider } from "@garam/design/cowork/env/env.tsx";
import { History } from "@garam/design/cowork/history/history.tsx";
import { useVersions } from "@garam/design/cowork/history/use-versions.ts";
import { PageView } from "@garam/design/cowork/page/page-view.tsx";
import { usePage } from "@garam/design/cowork/page/use-page.ts";
import { Palette } from "@garam/design/cowork/palette/palette.tsx";
import type {
  Block,
  Kind,
  Page,
  PropDef,
  Value,
  Version,
  ViewType,
} from "@garam/design/cowork/port/model.ts";
import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import { Download, Pin, PinOff } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { CopyField } from "@/components/copy-field";
import {
  createCoworkPort,
  isBuiltin,
  pinCoworkNode,
  readProps,
  readTree,
  unpinCoworkNode,
  withBuiltins,
  type Builtin,
  type WirePage,
  type WireSheet,
} from "@/features/orgs/actions";
import type {
  CoworkComment,
  CoworkPerson,
  CoworkSharing,
} from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import { CanvasSection } from "./canvas-editor";
import { CanvasView } from "./canvas-view";
import { Comments } from "./comments";
import { useCoworkEnv, useFormatWords } from "./env";
import { ExportMenu } from "./export-menu";
import { coworkHref, TYPE_ICON } from "./links";
import { notify } from "./toasts";

export interface CoworkScreenProps {
  org: string;
  /** The page on screen, with its body. */
  page: WirePage;
  /** Every page of the tree, without bodies. */
  tree: WirePage[];
  people: CoworkPerson[];
  timeZone: string;
  mayWrite: boolean;
  /** Null where the server did not let them be read. */
  comments: CoworkComment[] | null;
  sharing: CoworkSharing | null;
  backlinks: WirePage[];
  pinned: boolean;
}

type ListedView = Exclude<ViewType, "list">;

/** The sheet with the layout's view first, made where there is none. */
function withView(
  sheet: WireSheet,
  layout: ListedView,
  name: string,
  change: { groupBy?: string; dateBy?: string } = {},
): WireSheet {
  const found = sheet.views.find((v) => v.layout === layout);
  const view = found ?? {
    id: `${layout}-${Date.now().toString(36)}`,
    name,
    layout,
    filter: [],
    sort: [],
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
      ...sheet.views.filter((v) => v.id !== view.id),
    ],
  };
}

// The server keeps the ID a sheet's property and option are sent with.
const newId = () => crypto.randomUUID().replaceAll("-", "").slice(0, 16);

const said = (error: unknown) =>
  error instanceof Error ? error.message : String(error);

/**
 * One page of the Cowork: the shared screens over the console's port
 * (ADR-0370), with what only the web has beside them: the pin, the
 * export, the public link's address, the comments and what links it.
 */
export function CoworkScreen(props: CoworkScreenProps) {
  const env = useCoworkEnv(props.people);
  return (
    <CoworkProvider env={env}>
      <Screen {...props} viewer={env.viewer} />
    </CoworkProvider>
  );
}

function Screen({
  org,
  page: opened,
  tree: wires,
  people,
  timeZone,
  mayWrite,
  comments,
  sharing,
  backlinks,
  pinned,
  viewer,
}: CoworkScreenProps & { viewer: string }) {
  const t = useTranslator();
  const router = useRouter();
  const formatWords = useFormatWords();
  const hydrated = useHydrated();
  const id = opened.id;
  const port = useMemo(
    () => createCoworkPort(org, { timeZone }),
    [org, timeZone],
  );
  const live = usePage(port, id);
  const tree = useMemo(() => readTree(wires, timeZone), [wires, timeZone]);
  const byId = useMemo(() => new Map(wires.map((w) => [w.id, w])), [wires]);

  // What the pages inside are read again after.
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  const [items, setItems] = useState<Page[]>([]);
  const [listOnly, setListOnly] = useState(false);
  const [columns, setColumns] = useState<string[]>();
  const [chat, setChat] = useState(false);
  const [history, setHistory] = useState(false);
  const [preview, setPreview] = useState<Version | null>(null);
  const [picking, setPicking] = useState<{
    done: (picked: string | { title: string }) => void;
  }>();
  const titleRef = useRef<HTMLDivElement>(null);
  const focusBack = useRef<() => void>(() => {});

  const run = useCallback(
    async <T,>(work: () => Promise<T>): Promise<T | undefined> => {
      try {
        return await work();
      } catch (error) {
        notify(said(error));
        return undefined;
      }
    },
    [],
  );

  const versions = useVersions(port, id, history, notify, live.adopt);

  const current: Page | null = live.page && {
    ...live.page,
    order: tree[id]?.order ?? 0,
    view: listOnly ? "list" : live.page.view,
    columns,
    ...(sharing &&
      (sharing.shares.length > 0 || sharing.listedOnly) && {
        share: sharing.shares.map((s) => ({ who: s.recipient, role: s.role })),
        restricted: sharing.listedOnly,
      }),
    publicLink: Boolean(sharing?.publication),
  };

  const gathers =
    current !== null &&
    (current.collection || wires.some((w) => w.parent === id));
  const view = current?.view;
  useEffect(() => {
    if (!gathers || !view) return;
    let going = true;
    port.queryView(id, view).then(
      (found) => {
        if (going) setItems(found);
      },
      (error: unknown) => {
        if (going) notify(said(error));
      },
    );
    return () => {
      going = false;
    };
    // `wires` changes where a write anywhere in the tree was kept.
  }, [port, id, view, gathers, tick, wires]);

  if (live.fault) return <Refusal>{live.fault.message}</Refusal>;
  if (!current) {
    return (
      <p role="status" className="p-6 text-sm text-muted-foreground">
        {t("console.loading")}
      </p>
    );
  }

  const pages: Record<string, Page> = { ...tree };
  for (const item of items) {
    pages[item.id] = { ...item, order: tree[item.id]?.order ?? item.order };
  }
  pages[id] = current;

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
      (parent !== null && tree[parent]?.collection === true && prop !== "when"),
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
  const go = (to: string) => router.push(coworkHref(org, to));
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
    setListOnly(of === "list");
    if (of === "list") return;
    void onSheet(id, (s) => withView(s, of, t(`cowork.w.view.${of}`)));
  };

  const setValue = (of: string, prop: string, value: Value | null) =>
    void run(async () => {
      const next = await port.setPageValues(of, { [prop]: value });
      if (of === id) live.adopt(next);
      reload();
    });

  const addOption = async (of: string | null, prop: string, option: string) => {
    if (!of || isBuiltin(prop)) {
      notify(t("cowork.builtin"));
      return "";
    }
    const made = { id: newId(), name: option, color: "gray" as const };
    const kept = await onSheet(of, (s) => ({
      ...s,
      properties: s.properties.map((p) =>
        p.id === prop ? { ...p, options: [...(p.options ?? []), made] } : p,
      ),
    }));
    return kept ? made.id : "";
  };

  const addProp = async (of: string, prop: string, kind: Kind) => {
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
      const next = await port.changeSheet(of, (s) => ({
        ...s,
        properties: [
          ...s.properties,
          {
            ...made,
            kind,
            options: made.options?.map((o) => ({
              ...o,
              color: "gray" as const,
            })),
          },
        ],
      }));
      if (of === id) live.adopt(next);
    } catch (error) {
      notify(said(error));
      throw error;
    }
    reload();
    return made;
  };

  const changeProp = (
    of: string | null,
    prop: string,
    change: (s: WireSheet) => WireSheet,
  ) => {
    if (!of || isBuiltin(prop)) {
      notify(t("cowork.builtin"));
      return;
    }
    void onSheet(of, change);
  };
  const renameProp = (of: string | null, prop: string, to: string) =>
    changeProp(of, prop, (s) => ({
      ...s,
      properties: s.properties.map((p) =>
        p.id === prop ? { ...p, name: to } : p,
      ),
    }));
  const removeProp = (of: string | null, prop: string) =>
    changeProp(of, prop, (s) => ({
      ...s,
      properties: s.properties.filter((p) => p.id !== prop),
    }));

  /** Makes a page inside `of`, after the last one there. */
  const createIn = async (of: string | null, title = "") => {
    const made = await port.createPage(of, childrenOfPage(of).at(-1)?.id);
    if (title) await port.changePage(made.id, { title }, made.version);
    reload();
    return made.id;
  };

  const trash = () =>
    void run(async () => {
      await port.trashPage(id);
      notify(t("cowork.trashed", { name: titleOf(id) }), {
        label: t("cowork.w.restore"),
        run: () =>
          void run(async () => {
            await port.restorePage(id);
            go(id);
          }),
      });
      router.push(coworkHref(org, parent ?? undefined));
    });

  const duplicate = () =>
    void run(async () => {
      const made = await port.createPage(parent, id);
      await port.changePage(
        made.id,
        {
          title: t("cowork.copyOf", { name: titleOf(id) }),
          blocks: current.blocks.map((b) => ({
            ...b,
            id: block(b.type, b.by).id,
          })),
        },
        made.version,
      );
      go(made.id);
    });

  const saveTemplate = () => {
    if (!parent) {
      notify(t("cowork.template.top"));
      return;
    }
    const template = toMarkdown(current.blocks, titleOf);
    void onSheet(parent, (s) => ({ ...s, template })).then((kept) => {
      if (kept) notify(t("cowork.template.saved"));
    });
  };

  const template = parentWire?.sheet.template;

  const body = (blocks: Block[], readOnly: boolean) => {
    if (ownWire.kind === "canvas") {
      const content = ownWire.body ?? opened.body ?? "";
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
          version={current.version}
          content={content}
        >
          {drawn}
        </CanvasSection>
      );
    }
    if (ownWire.kind === "file") {
      return ownWire.file ? (
        <a
          href={`${coworkHref(org, id)}/file`}
          download
          className="inline-flex items-center gap-2 text-sm font-medium underline-offset-4 hover:underline"
        >
          <Download aria-hidden className="size-4" />
          {t("cowork.download")}
        </a>
      ) : (
        <p className="text-sm text-muted-foreground">{t("cowork.noFile")}</p>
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
          setView,
          createPage: (title) => createIn(id, title),
          pickPage: (done) => setPicking({ done }),
          focusTitle: () => titleRef.current?.focus(),
        }}
        botActions={{
          bots: [],
          // A bot is asked in a chat: the console writes no bot line.
          ask: () => notify(t("cowork.askInChat")),
          takeBack: (who, since) => void versions.actions.takeBack(who, since),
          taskStart: () => undefined,
        }}
      />
    );
  };

  // A canvas and a file have no lines, so the screen is not to offer a
  // template for an empty page.
  const shown: Page =
    ownWire.kind === "canvas" || ownWire.kind === "file"
      ? {
          ...current,
          blocks: [{ id: "body", type: "canvas", text: "", by: current.by }],
        }
      : current;

  // A page in the trash is read until it is restored.
  const role = mayWrite && !current.trashed ? live.role : "view";
  const publicLink = sharing?.publication
    ? `/p/${encodeURIComponent(sharing.publication.token)}`
    : undefined;
  const Icon = TYPE_ICON[ownWire.kind];

  return (
    <div className="flex min-h-full flex-col gap-3">
      <div className="flex flex-wrap items-center justify-end gap-2">
        {mayWrite && (
          <form
            action={async (data) => {
              const done = await (pinned ? unpinCoworkNode : pinCoworkNode)(
                { status: "idle" },
                data,
              );
              if (done.status === "error" && done.message) {
                notify(done.message);
              }
            }}
          >
            <input type="hidden" name="org" value={org} />
            <input type="hidden" name="id" value={id} />
            <Button type="submit" variant="outline" disabled={!hydrated}>
              {pinned ? <PinOff aria-hidden /> : <Pin aria-hidden />}
              {t(pinned ? "cowork.unpin" : "cowork.pin")}
            </Button>
          </form>
        )}
        {ownWire.kind === "page" && (
          <ExportMenu href={`${coworkHref(org, id)}/export`} />
        )}
      </div>
      {publicLink && hydrated && (
        <CopyField
          label={t("cowork.publish.link")}
          value={`${window.location.origin}${publicLink}`}
        />
      )}
      <PageView
        page={shown}
        pages={pages}
        sheet={sheet}
        role={role}
        orgDefault="edit"
        owner={people.find((p) => p.owner)?.id ?? ""}
        save={live.save}
        here={[]}
        chats={comments?.length ?? 0}
        chatOpen={chat}
        preview={preview}
        openHistory={(restoreFocus) => {
          focusBack.current = restoreFocus;
          setHistory(true);
        }}
        closePreview={() => setPreview(null)}
        templates={
          parentWire && template
            ? [
                {
                  id: parentWire.id,
                  name: t("cowork.template.of", {
                    name: titleOf(parentWire.id),
                  }),
                },
              ]
            : []
        }
        titleRef={titleRef}
        actions={{
          go,
          setTitle: live.setTitle,
          setBlocks: live.setBlocks,
          setView,
          setValue: (prop, value) => setValue(id, prop, value),
          handTo: (bot) => setValue(id, "assignee", bot),
          addOption: (prop, option) => addOption(parent, prop, option),
          addProp: (prop, kind) => {
            if (!parent) {
              notify(t("cowork.template.top"));
              return;
            }
            void run(() => addProp(parent, prop, kind));
          },
          renameProp: (prop, to) => renameProp(parent, prop, to),
          removeProp: (prop) => removeProp(parent, prop),
          trash,
          duplicate,
          saveTemplate,
          applyTemplate: () => {
            if (template) live.setBlocks(fromMarkdown(template, viewer));
          },
          askBot: () => notify(t("cowork.askInChat")),
          setShare: (grants, restricted) =>
            void run(async () => {
              await port.setSharing(id, grants ?? [], restricted ?? false);
              router.refresh();
            }),
          setOrgRole: () => notify(t("cowork.orgRole")),
          setPublicLink: (on) =>
            void run(async () => {
              await port.publish(id, on);
              router.refresh();
            }),
          retrySave: () => void live.retry(),
          resolveSave: live.resolve,
          toggleChat: () => setChat((open) => !open),
        }}
        body={body}
        inside={(readOnly) => (
          <Collection
            page={collected}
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
              create: async (values) => {
                const made = await createIn(id);
                if (Object.keys(values).length > 0) {
                  await port.setPageValues(made, values);
                  reload();
                }
                return made;
              },
              setView,
              setTitle: (of, title) =>
                void run(async () => {
                  const item = items.find((x) => x.id === of);
                  if (!item) return;
                  await port.changePage(of, { title }, item.version);
                  reload();
                }),
              setValue,
              movePage: (of, before) =>
                void run(async () => {
                  const rest = items.filter((x) => x.id !== of);
                  const at = before
                    ? rest.findIndex((x) => x.id === before)
                    : rest.length;
                  await port.movePage(of, id, rest[at - 1]?.id);
                  reload();
                }),
              moveProp: (prop, index) =>
                changeProp(id, prop, (s) => {
                  const moved = s.properties.find((p) => p.id === prop);
                  if (!moved) return s;
                  const rest = s.properties.filter((p) => p.id !== prop);
                  rest.splice(index, 0, moved);
                  return { ...s, properties: rest };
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
                <Link
                  href={coworkHref(org, from.id)}
                  className="inline-flex items-center gap-2 underline-offset-4 hover:underline"
                >
                  <Icon aria-hidden className="size-4" />
                  {from.title || t("cowork.w.untitled")}
                </Link>
              </li>
            ))}
          </ul>
        </nav>
      )}
      {chat && comments && (
        <div className="px-6">
          <Comments
            comments={comments}
            target={{ org, id }}
            mayComment={mayWrite}
          />
        </div>
      )}
      <FormatBubble
        t={formatWords}
        findPages={(query) =>
          Object.values(pages)
            .filter(
              (p) =>
                !p.trashed &&
                p.title.toLowerCase().includes(query.toLowerCase()),
            )
            .sort((a, b) => b.at - a.at)
            .slice(0, 5)
            .map((p) => ({ id: p.id, title: p.title }))
        }
      />
      <History
        key={id}
        open={history}
        close={() => {
          setHistory(false);
          setPreview(null);
        }}
        closed={() => focusBack.current()}
        preview={setPreview}
        versions={versions.versions}
        hasChildren={childrenOfPage(id).length > 0}
        actions={versions.actions}
      />
      {versions.fault && <Refusal>{versions.fault.message}</Refusal>}
      {picking && (
        <Palette
          pages={pages}
          open
          picking
          close={() => setPicking(undefined)}
          go={go}
          pick={(picked) => {
            picking.done(picked);
            setPicking(undefined);
          }}
          make={(title) => void run(() => createIn(id, title))}
          restore={(of) => void run(() => port.restorePage(of))}
          commands={[]}
        />
      )}
    </div>
  );
}
