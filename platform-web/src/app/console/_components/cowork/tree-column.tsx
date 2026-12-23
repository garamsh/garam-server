"use client";

import { CoworkProvider, useEnv } from "@garam/design/cowork/env/env.tsx";
import {
  PageTree,
  type TreeMove,
} from "@garam/design/cowork/tree/page-tree.tsx";
import { sendToDrawer } from "@garam/design/cowork/files/drawer-uploads.ts";
import { Pin } from "lucide-react";
import { usePathname, useRouter } from "next/navigation";
import { useMemo } from "react";

import { readTree } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { IntentLink } from "../intent-link";
import { parseConsolePath } from "../navigation";
import { moveReaches } from "./access";
import { drawerWrite, mayBeDrawer } from "./drawers";
import { useCoworkEnv } from "./env";
import { coworkHref, TYPE_ICON } from "./links";
import { useFiles, usePort } from "./ports";
import { withoutFiles } from "./without-files";
import { useShellCowork, type ShellCowork } from "./report";
import { notify } from "./toasts";
import { trashPage } from "./trash-page";

const ROW =
  "flex items-center gap-2 rounded-md px-3 py-1.5 text-sm outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-accent aria-[current=page]:font-medium";

/**
 * The organization's Cowork in the list column: the pins and the shared
 * page tree (ADR-0390).
 */
export function CoworkColumn({ onNavigate }: { onNavigate?: () => void }) {
  const shell = useShellCowork();
  if (shell === undefined) return null;
  return <Column key={shell.org} shell={shell} onNavigate={onNavigate} />;
}

function Column({
  shell,
  onNavigate,
}: {
  shell: ShellCowork;
  onNavigate?: () => void;
}) {
  const user = shell.people.find((p) => p.you)?.id ?? "";
  const files = useFiles(shell.org, usePort(user, shell.org));
  const extra = useMemo(
    () => ({ files, signedIn: { person: user, org: shell.org } }),
    [files, user, shell.org],
  );
  const env = useCoworkEnv(shell.people, shell.teams, undefined, extra);
  return (
    <CoworkProvider env={env}>
      <Rows shell={shell} onNavigate={onNavigate} />
    </CoworkProvider>
  );
}

function Rows({
  shell,
  onNavigate,
}: {
  shell: ShellCowork;
  onNavigate?: () => void;
}) {
  const { org, timeZone } = shell;
  const t = useTranslator();
  const router = useRouter();
  const location = parseConsolePath(usePathname());
  const current = location.kind === "org" ? (location.item ?? null) : null;
  const port = usePort(shell.people.find((p) => p.you)?.id ?? "", org);
  const env = useEnv();
  const { people, teams } = env;
  // A page with access of its own takes none from those above, which the
  // tree says: no share list is read to draw it. A row is marked where the
  // server says its page is shared.
  const pages = useMemo(() => {
    const read = readTree(shell.tree, timeZone);
    for (const { id, access, reserved } of shell.tree) {
      // The bots' memory is no row of the tree (ADR-0390).
      if (reserved === "memory") delete read[id];
      else if (access.own && read[id]) read[id] = { ...read[id], share: [] };
    }
    return read;
  }, [shell.tree, timeZone]);
  // A drawer's files are its own to list, not rows of the tree.
  const drawn = useMemo(() => withoutFiles(pages), [pages]);
  const roles = useMemo(
    () => new Map(shell.tree.map((p) => [p.id, p.access.role])),
    [shell.tree],
  );
  const wires = useMemo(
    () => new Map(shell.tree.map((p) => [p.id, p])),
    [shell.tree],
  );
  const run = async (work: () => Promise<unknown>) => {
    try {
      await work();
    } catch (error) {
      notify(error instanceof Error ? error.message : String(error));
    }
  };
  const open = (id: string) => {
    onNavigate?.();
    router.push(coworkHref(org, id));
  };
  const childrenOf = (parent: string | null) =>
    Object.values(pages)
      .filter((p) => p.parent === parent)
      .sort((a, b) => a.order - b.order);

  const create = (parent: string | null) =>
    run(async () => {
      const made = await port.createPage(parent, childrenOf(parent).at(-1)?.id);
      open(made.id);
    });

  const trash = (id: string) => {
    // The open page goes where it is this one or one under it.
    let at = current;
    while (at && at !== id) at = pages[at]?.parent ?? null;
    void trashPage({
      port,
      org,
      t,
      router,
      id,
      name: pages[id]?.title || t("cowork.w.untitled"),
      parent: pages[id]?.parent ?? null,
      open: at ? (current ?? undefined) : undefined,
    });
  };
<<<<<<< HEAD
  // A server that knows no drawers leaves the page a page, and is said so.
  const drawer = (work: () => Promise<unknown>) =>
    run(() =>
      work().catch((error: unknown) => {
        if ((error as { code?: string }).code !== "cowork.drawer_unknown") {
          throw error;
        }
        notify(t("cowork.noDrawers"));
      }),
    );
=======
  const drawer = (
    work: () => Promise<unknown>,
    refusal: "cowork.noDrawers" | "cowork.pageNoDrawer",
  ) => run(() => drawerWrite(work, () => notify(t(refusal))));
  const newDrawer = () =>
    drawer(async () => {
      const made = await port.createPage(null, childrenOf(null).at(-1)?.id, {
        drawer: true,
      });
      open(made.id);
    }, "cowork.pageNoDrawer");

>>>>>>> origin/dev
  const rules = {
    owner: shell.people.find((p) => p.owner)?.id ?? "",
    orgDefault: "edit" as const,
  };

  const move = ({ id, parent, before, drawerNested }: TreeMove) =>
    run(async () => {
      const was = pages[id]?.parent ?? null;
      const siblings = childrenOf(was);
      const after = siblings[siblings.findIndex((p) => p.id === id) - 1]?.id;
      const rest = childrenOf(parent).filter((p) => p.id !== id);
      const at = before ? rest.findIndex((p) => p.id === before) : rest.length;
      // Asked before the move: the sharing read after it says where the
      // page went.
      const reaches = await moveReaches(
        port,
        shell.tree,
        pages,
        id,
        parent,
        { ...rules, teams },
        people.map((p) => p.id),
      ).catch(() => false);
      await port.movePage(id, parent, rest[at - 1]?.id);
      // Said after the move, with the way back.
      const said = [
        reaches && t("cowork.w.moveChangesAccess"),
        drawerNested && t("cowork.w.moved.nested"),
      ].filter(Boolean);
      if (said.length > 0) {
        notify(said.join(" "), {
          label: t("cowork.moveBack"),
          run: () => void run(() => port.movePage(id, was, after)),
        });
      }
    });

  return (
    <div className="flex flex-col gap-2">
      {shell.pins.length > 0 && (
        <ul aria-label={t("cowork.pinned")} className="flex flex-col gap-px">
          {shell.pins.map((pin) => (
            <li key={pin.id}>
              <IntentLink
                href={coworkHref(org, pin.id)}
                onClick={onNavigate}
                aria-current={pin.id === current ? "page" : undefined}
                className={ROW}
              >
                <Pin aria-hidden className="size-4" />
                <span className="truncate">
                  {pin.title || t("cowork.w.untitled")}
                </span>
              </IntentLink>
            </li>
          ))}
        </ul>
      )}
      <PageTree
        pages={drawn}
        current={current}
        roleOn={(page) => roles.get(page.id) ?? "view"}
        rules={rules}
        iconOf={(page) => TYPE_ICON[wires.get(page.id)?.kind ?? "page"]}
        onOpen={open}
        onNewPage={(parent) => void create(parent)}
        onMove={(to) => void move(to)}
        onTrash={trash}
        onFiles={(id, dropped, folder) => {
          if (folder) notify(env.t("drawer.noFolders"));
          sendToDrawer(env, id, dropped);
        }}
        onDrawer={
          shell.drawers
            ? (id, on) => void drawer(() => port.setDrawer!(id, on))
            : undefined
        }
        mayBeDrawer={(page) => {
          const wire = wires.get(page.id);
          return !!wire && mayBeDrawer(wire);
        }}
      />
    </div>
  );
}
