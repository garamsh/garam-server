"use client";

import { useRouter } from "next/navigation";
import { useLayoutEffect, useMemo, useRef, useState } from "react";

import { SkillsProvider } from "@garam/design/skills/env.tsx";
import { type LibraryAt, SkillLibrary } from "@garam/design/skills/library.tsx";

import {
  useAddressItem,
  useAddressValue,
  writeAddress,
} from "@/hooks/use-address";

import { OpenMenu } from "../tasks/open-menu";
import { libraryPort } from "./library-port";
import { useSkillsEnv } from "./skills-port";

type View = NonNullable<LibraryAt["view"]>;

// The view `?skill=` names, as `public-<id>` or `own-<id>`.
function viewNamed(value: string | null): View | undefined {
  const [, of, id] = /^(public|own)-(.+)$/.exec(value ?? "") ?? [];
  return of && id ? { of: of as "public" | "own", id } : undefined;
}

/**
 * Where the library stands, as `?tab=` and `?skill=` say. A skill read
 * before it is added is text on its way in, which the address does not
 * hold.
 */
function useLibraryAddress(): { at: LibraryAt; go: (next: LibraryAt) => void } {
  const tab = useAddressValue("tab") === "mine" ? "mine" : "browse";
  const skill = useAddressItem("skill");
  const here = `${tab} ${skill.value ?? ""}`;
  // Held for the address it was read at, and gone once that changes.
  const [preview, setPreview] = useState<{ at: string; view: View }>();
  if (preview && preview.at !== here) setPreview(undefined);
  return {
    at: {
      tab,
      view: preview?.at === here ? preview.view : viewNamed(skill.value),
    },
    go(next) {
      const view = next.view;
      if (view?.of === "preview") return setPreview({ at: here, view });
      setPreview(undefined);
      const named = view ? `${view.of}-${view.id}` : null;
      if (next.tab !== tab) {
        writeAddress(
          { tab: next.tab === "mine" ? "mine" : null, skill: named },
          "push",
        );
      } else if (named) skill.open(named);
      else skill.close();
    },
  };
}

/**
 * Brings a list back to where it was scrolled: the library draws a
 * skill in the place of its list, in the same box.
 */
function useListScroll(at: LibraryAt) {
  const scrolled = useRef<Partial<Record<LibraryAt["tab"], number>>>({});
  const box = useRef<Element | null>(null);
  const view = at.view ? JSON.stringify(at.view) : "";
  useLayoutEffect(() => {
    if (box.current)
      box.current.scrollTop = view ? 0 : (scrolled.current[at.tab] ?? 0);
  }, [at.tab, view]);
  return (event: React.UIEvent) => {
    box.current = event.target as Element;
    if (!view) scrolled.current[at.tab] = box.current.scrollTop;
  };
}

/**
 * The skill library, and where a skill written in it goes: the chosen
 * organization, absent where the person may apply none there.
 */
export function ConsoleSkillLibrary({ org }: { org?: string }) {
  const router = useRouter();
  const env = useSkillsEnv();
  const port = useMemo(
    () =>
      libraryPort(
        org
          ? {
              org,
              written: (skill) =>
                router.push(
                  `/console/orgs/${org}/skills/${encodeURIComponent(skill)}`,
                ),
            }
          : undefined,
      ),
    [org, router],
  );
  const { at, go } = useLibraryAddress();
  const keepScroll = useListScroll(at);
  return (
    <SkillsProvider env={env}>
      <div className="contents" onScrollCapture={keepScroll}>
        {/* On a narrow screen the library's title row is the one bar. */}
        <SkillLibrary port={port} lead={<OpenMenu />} at={at} go={go} />
      </div>
    </SkillsProvider>
  );
}
