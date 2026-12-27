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
 * Brings the list back to where it was scrolled. The page grows with
 * what it holds, so the window scrolls, and the library draws a skill
 * in the place of its list.
 */
function useListScroll(at: LibraryAt) {
  const view = at.view ? JSON.stringify(at.view) : "";
  const left = useRef(0);
  const shown = useRef(view);
  useLayoutEffect(() => {
    const was = shown.current;
    shown.current = view;
    if (view) {
      window.scrollTo(0, 0);
      return;
    }
    if (was) window.scrollTo(0, left.current);
    const keep = () => {
      left.current = window.scrollY;
    };
    keep();
    window.addEventListener("scroll", keep);
    return () => window.removeEventListener("scroll", keep);
  }, [view]);
}

/**
 * The skill library, and where a skill written in it goes: the chosen
 * organization, absent where the person may apply none there.
 */
export function ConsoleSkillLibrary({
  org,
  download,
}: {
  org?: string;
  // Where the desktop app is had.
  download: string;
}) {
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
  useListScroll(at);
  return (
    <SkillsProvider env={env}>
      {/* On a narrow screen the library's title row is the one bar. */}
      <SkillLibrary
        port={port}
        lead={<OpenMenu />}
        at={at}
        go={go}
        download={() => window.location.assign(download)}
      />
    </SkillsProvider>
  );
}
