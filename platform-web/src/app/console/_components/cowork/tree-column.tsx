"use client";

import { CoworkProvider } from "@garam/design/cowork/env/env.tsx";
import { Palette } from "@garam/design/cowork/palette/palette.tsx";
import type { Page } from "@garam/design/cowork/port/model.ts";
import {
  PageTree,
  type TreeMove,
} from "@garam/design/cowork/tree/page-tree.tsx";
import { Brain, Pin, Plus, Trash2 } from "lucide-react";
import { usePathname, useRouter } from "next/navigation";
import { useMemo, useState } from "react";

import { createCoworkPort, readTree } from "@/features/orgs/actions";
import { Button } from "@garam/design/ui/button";
import { useTranslator } from "@/lib/messages/locale-context";

import { IntentLink } from "../intent-link";
import { parseConsolePath } from "../navigation";
import { useOwnAccess } from "./access";
import { useCoworkEnv } from "./env";
import { coworkHref } from "./links";
import { useShellCowork, type ShellCowork } from "./report";
import { notify } from "./toasts";

const ROW =
  "flex items-center gap-2 rounded-md px-3 py-1.5 text-sm outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-accent aria-[current=page]:font-medium";

/**
 * The organization's Cowork in the list column: the pins, the shared
 * page tree, and at the bottom the bots' memory and the trash.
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
  const env = useCoworkEnv(shell.people, shell.teams);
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
  const { org, mayWrite, timeZone } = shell;
  const t = useTranslator();
  const router = useRouter();
  const location = parseConsolePath(usePathname());
  const current = location.kind === "org" ? (location.item ?? null) : null;
  const port = useMemo(
    () => createCoworkPort(org, { timeZone }),
    [org, timeZone],
  );
  const own = useOwnAccess(port, shell.tree);
  const pages = useMemo(() => {
    const read = readTree(shell.tree, timeZone);
    for (const [id, access] of Object.entries(own)) {
      if (read[id]) read[id] = { ...read[id], ...access };
    }
    return read;
  }, [shell.tree, timeZone, own]);
  const roles = useMemo(
    () => new Map(shell.tree.map((p) => [p.id, p.access.role])),
    [shell.tree],
  );
  // The trash is read as it is opened.
  const [trashed, setTrashed] = useState<Page[]>();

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

  const create = (parent: string | null, title = "") =>
    run(async () => {
      const made = await port.createPage(parent, childrenOf(parent).at(-1)?.id);
      if (title) await port.changePage(made.id, { title }, made.version);
      open(made.id);
    });

  const move = ({ id, parent, before, changesAccess }: TreeMove) =>
    run(async () => {
      const was = pages[id]?.parent ?? null;
      const siblings = childrenOf(was);
      const after = siblings[siblings.findIndex((p) => p.id === id) - 1]?.id;
      const rest = childrenOf(parent).filter((p) => p.id !== id);
      const at = before ? rest.findIndex((p) => p.id === before) : rest.length;
      await port.movePage(id, parent, rest[at - 1]?.id);
      // Said after the move, with the way back.
      if (changesAccess) {
        notify(t("cowork.w.moveChangesAccess"), {
          label: t("cowork.moveBack"),
          run: () => void run(() => port.movePage(id, was, after)),
        });
      }
    });

  const openTrash = () =>
    run(async () => {
      setTrashed(await port.listPages(null, { trashed: true }));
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
        pages={pages}
        current={current}
        roleOn={(page) => (mayWrite ? (roles.get(page.id) ?? "view") : "view")}
        rules={{
          owner: shell.people.find((p) => p.owner)?.id ?? "",
          orgDefault: "edit",
        }}
        onOpen={open}
        onNewPage={(parent) => void create(parent)}
        onMove={(to) => void move(to)}
      />
      {mayWrite && (
        <Button
          variant="ghost"
          size="sm"
          className="justify-start"
          onClick={() => void create(null)}
        >
          <Plus aria-hidden />
          {t("cowork.w.newPage")}
        </Button>
      )}
      <div className="flex flex-col gap-px">
        {shell.memory && (
          <IntentLink
            href={coworkHref(org, shell.memory)}
            onClick={onNavigate}
            aria-current={shell.memory === current ? "page" : undefined}
            className={ROW}
          >
            <Brain aria-hidden className="size-4" />
            {t("cowork.memory")}
          </IntentLink>
        )}
        <button type="button" className={ROW} onClick={() => void openTrash()}>
          <Trash2 aria-hidden className="size-4" />
          {t("cowork.w.trash")}
        </button>
      </div>
      {trashed && (
        <Palette
          pages={Object.fromEntries(
            [...Object.values(pages), ...trashed].map((p) => [p.id, p]),
          )}
          open
          picking={false}
          start={t("cowork.w.trash")}
          close={() => setTrashed(undefined)}
          go={(id) => {
            setTrashed(undefined);
            open(id);
          }}
          pick={() => {}}
          make={(title) => void create(null, title)}
          restore={(id) =>
            void run(async () => {
              await port.restorePage(id);
              setTrashed(undefined);
              open(id);
            })
          }
          commands={[]}
        />
      )}
    </div>
  );
}
