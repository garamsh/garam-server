"use client";

import { CoworkProvider, useEnv } from "@garam/design/cowork/env/env.tsx";
import { MenuEntries } from "@garam/design/cowork/page/menu-entries.tsx";
import { trashEntry } from "@garam/design/cowork/page/more.ts";
import { canEdit, countUnder } from "@garam/design/cowork/tree/tree.ts";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { MoreHorizontal } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";

import { readTree, type WirePage } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { useCoworkEnv } from "./env";
import { coworkHref, TYPE_ICON } from "./links";
import { usePort } from "./ports";
import { useShellCowork, type ShellCowork } from "./report";
import { trashPage } from "./trash-page";

/**
 * The pages at the top, each with the menu the tree's rows have, so a
 * page that does not open can still be put away. The menus take what the
 * route reports for the column, and keep their place until it has.
 */
export function HomePages({ org, pages }: { org: string; pages: WirePage[] }) {
  const shell = useShellCowork();
  return (
    <ul className="flex flex-col divide-y">
      {pages.map((page) => {
        const Icon = TYPE_ICON[page.kind];
        return (
          <li key={page.id} className="group/row flex items-center gap-2">
            <Link
              href={coworkHref(org, page.id)}
              className="flex min-w-0 flex-1 items-center gap-3 py-2 text-sm underline-offset-4 hover:underline"
            >
              <Icon aria-hidden className="size-4 text-muted-foreground" />
              <HomeTitle title={page.title} />
            </Link>
            <span className="flex size-6 shrink-0 items-center justify-center touch:size-11">
              {shell && canEdit(page.access.role) && (
                <RowActions shell={shell} page={page} />
              )}
            </span>
          </li>
        );
      })}
    </ul>
  );
}

function HomeTitle({ title }: { title: string }) {
  const t = useTranslator();
  return (
    <span className="min-w-0 wrap-anywhere">
      {title || t("cowork.w.untitled")}
    </span>
  );
}

function RowActions({ shell, page }: { shell: ShellCowork; page: WirePage }) {
  const env = useCoworkEnv(shell.people, shell.teams);
  return (
    <CoworkProvider env={env}>
      <RowMenu shell={shell} page={page} />
    </CoworkProvider>
  );
}

// Shown under the pointer and at the keyboard's focus, and always on a
// touch screen.
function RowMenu({ shell, page }: { shell: ShellCowork; page: WirePage }) {
  const t = useTranslator();
  const { t: word } = useEnv();
  const router = useRouter();
  const { org, timeZone } = shell;
  const port = usePort(shell.people.find((p) => p.you)?.id ?? "", org);
  const trash = () =>
    void trashPage({
      port,
      org,
      t,
      router,
      id: page.id,
      name: page.title || t("cowork.w.untitled"),
      parent: null,
      under: countUnder(readTree(shell.tree, timeZone), page.id),
    });
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={word("pageMenu")}
        className="flex size-6 items-center justify-center rounded text-muted-foreground opacity-0 transition-opacity duration-100 outline-none group-focus-within/row:opacity-100 group-hover/row:opacity-100 hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/50 data-[state=open]:opacity-100 touch:size-11 touch:opacity-100"
      >
        <MoreHorizontal aria-hidden className="size-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-auto min-w-44">
        <MenuEntries entries={[trashEntry(word, trash)]} />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
