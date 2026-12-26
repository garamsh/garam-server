"use client";

import { CoworkProvider, useEnv } from "@garam/design/cowork/env/env.tsx";
import {
  PageTree,
  type TreeMove,
} from "@garam/design/cowork/tree/page-tree.tsx";
import { Palette } from "@garam/design/cowork/palette/palette.tsx";
import { EMPTY_MENU } from "@garam/design/cowork/tree/sections.ts";
import { canEdit, moveTargets } from "@garam/design/cowork/tree/tree.ts";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@garam/design/ui/alert-dialog";
import { sendToFolder } from "@garam/design/cowork/files/folder-uploads.ts";
import { usePathname, useRouter } from "next/navigation";
import { useMemo, useState } from "react";

import { readTree } from "@/features/orgs/actions";
import { useSkills } from "../skills/skills-port";
import { useTranslator } from "@/lib/messages/locale-context";

import { parseConsolePath } from "../navigation";
import { afterKept } from "./open-page";
import { folderWrite, mayBeFolder } from "./folders";
import { useCoworkEnv } from "./env";
import { coworkHref, TYPE_ICON } from "./links";
import { useFiles, usePort } from "./ports";
import { useCoworkMenu } from "./menu";
import { askTitle } from "./new-page";
import { withoutFiles } from "./without-files";
import { useShellCowork, type ShellCowork } from "./report";
import { notify, notifyFailure } from "./toasts";
import { trashPage } from "./trash-page";

/**
 * The organization's shared page tree, in Cowork's menu (ADR-0390,
 * ADR-0423).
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
  const { menu, change: changeMenu } = useCoworkMenu(org);
  const [asking, setAsking] = useState<{ about: string; move: () => void }>();
  // The page a place is being chosen for, from its row's menu.
  const [placing, setPlacing] = useState<string>();
  // Answered by a server with skills alone.
  const skills = useSkills(org);
  // A page with access of its own takes none from those above, which the
  // tree says: no share list is read to draw it. A row is marked where the
  // server says its page is shared.
  const pages = useMemo(() => {
    const read = readTree(shell.tree, timeZone);
    const wire = new Map(shell.tree.map((p) => [p.id, p]));
    // A reserved page is no row, nor is a page under it (ADR-0390),
    // but the skills' page (garam ADR-0429).
    const reserved = (id: string): boolean => {
      const page = wire.get(id);
      if (!page) return false;
      return (
        (!!page.reserved && page.reserved !== "skills") ||
        (!!page.parent && reserved(page.parent))
      );
    };
    for (const { id, access } of shell.tree) {
      if (reserved(id)) delete read[id];
      else if (access.own && read[id]) read[id] = { ...read[id], share: [] };
    }
    return read;
  }, [shell.tree, timeZone]);
  // A folder's files are its own to list, not rows of the tree.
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
      notifyFailure(error instanceof Error ? error.message : String(error));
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
  // The open page's words are kept first, so the copy has them.
  const duplicate = (id: string) =>
    afterKept(id, () => {
      void run(async () => {
        const from = await port.getPage(id);
        const made = await port.duplicatePage(
          id,
          t("cowork.copyOf", { name: from.title || t("cowork.w.untitled") }),
          from.blocks,
        );
        open(made.id);
      });
    });
  // A server that knows no folders leaves the page a page, and is said so.
  const folderRun = (work: () => Promise<unknown>) =>
    run(() => folderWrite(work, () => notifyFailure(t("cowork.noFolders"))));
  const newFolder = (parent: string | null) =>
    folderRun(async () => {
      const last = childrenOf(parent).at(-1)?.id;
      const made = await port.createPage(parent, last, { folder: true });
      askTitle(made.id);
      open(made.id);
    });
  const rules = {
    owner: shell.people.find((p) => p.owner)?.id ?? "",
    orgDefault: "edit" as const,
  };

  const move = ({ id, parent, before }: Omit<TreeMove, "changesAccess">) =>
    run(async () => {
      const from = pages[id]?.parent ?? null;
      const siblings = childrenOf(from);
      const was = siblings[siblings.findIndex((p) => p.id === id) - 1]?.id;
      const rest = childrenOf(parent).filter((p) => p.id !== id);
      const at = before ? rest.findIndex((p) => p.id === before) : rest.length;
      const after = rest[at - 1]?.id;
      // Nothing changes of who reaches a page reordered where it is.
      if (from === parent) return port.movePage(id, parent, after);
      const words = {
        name: pages[id]?.title || t("cowork.w.untitled"),
        place: parent
          ? pages[parent]?.title || t("cowork.w.untitled")
          : t("cowork.w.pages"),
      };
      const make = async (confirmed?: string, changesAccess?: boolean) => {
        await port.movePage(id, parent, after, confirmed);
        // Only who manages the page is sure to be let back.
        const back = !changesAccess || port.wire(id)?.access.role === "manage";
        notify(
          [t("cowork.movedTo", words), !back && t("cowork.w.moved.manager")]
            .filter(Boolean)
            .join(" "),
          back
            ? {
                label: t("cowork.moveBack"),
                undoFailed: t("undo.notUndone"),
                run: async () => {
                  const effect = await port.previewMove(id, from, was);
                  await port.movePage(id, from, was, effect.stamp);
                },
              }
            : undefined,
          org,
        );
      };
      // Asked once, as the move is made (ADR-0439 decision 12).
      const effect = await port.previewMove(id, parent, after);
      if (!effect.changesAccess) return make();
      setAsking({
        about: t("cowork.moveAskAbout", words),
        move: () => void run(() => make(effect.stamp, true)),
      });
    });

  return (
    <>
      <PageTree
        pages={drawn}
        current={current === "skills" ? null : current}
        skills={
          skills.data && {
            current: current === "skills",
            onOpen: () => open("skills"),
          }
        }
        roleOn={(page) => roles.get(page.id) ?? "view"}
        rules={rules}
        sections={{
          menu: menu ?? EMPTY_MENU,
          onMenu: changeMenu,
          mayCreate: shell.mayWrite,
          onNewTop: () => void create(null),
          onNewFolder: shell.folders
            ? (parent) => void newFolder(parent)
            : undefined,
          onRename: (id) => {
            askTitle(id);
            open(id);
          },
        }}
        onPickMove={setPlacing}
        iconOf={(page) => TYPE_ICON[wires.get(page.id)?.kind ?? "page"]}
        onOpen={open}
        onNewPage={(parent) => void create(parent)}
        onMove={(to) => void move(to)}
        onTrash={trash}
        onDuplicate={duplicate}
        // A copy would hold none of a file's bytes (ADR-0388).
        mayDuplicate={(page) => wires.get(page.id)?.kind !== "file"}
        onFiles={(id, dropped, directory) => {
          if (directory) notifyFailure(env.t("folder.noDirectories"));
          sendToFolder(env, id, dropped);
        }}
        onFolder={
          shell.folders
            ? (id, on) => void folderRun(() => port.setFolder!(id, on))
            : undefined
        }
        mayBeFolder={(page) => {
          const wire = wires.get(page.id);
          return !!wire && mayBeFolder(wire);
        }}
      />
      {asking && (
        <AlertDialog open onOpenChange={(on) => !on && setAsking(undefined)}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>{t("cowork.moveAsk")}</AlertDialogTitle>
              <AlertDialogDescription>{asking.about}</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{t("cowork.cancel")}</AlertDialogCancel>
              <AlertDialogAction onClick={asking.move}>
                {t("cowork.moveYes")}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      )}
      {placing !== undefined && (
        <Palette
          pages={drawn}
          open
          picking
          close={() => setPlacing(undefined)}
          go={open}
          pick={(picked) => {
            setPlacing(undefined);
            if (typeof picked === "string") {
              void move({ id: placing, parent: picked, before: null });
            }
          }}
          commands={[]}
          allow={moveTargets(drawn, placing, (to) =>
            canEdit(roles.get(to.id) ?? "view"),
          )}
          top={() => {
            setPlacing(undefined);
            void move({ id: placing, parent: null, before: null });
          }}
        />
      )}
    </>
  );
}
