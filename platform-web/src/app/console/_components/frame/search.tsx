"use client";

import { Command } from "cmdk";
import { Search, X } from "lucide-react";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";

import { personInitials } from "@garam/design/lib/person-initials";

import type { FoundKind } from "@/features/orgs/actions";
import type { MessageKey } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

import { orgHref } from "../navigation";
import { OBJECT_KIND, useObjectSearch } from "../object-search";

/** The kinds the bar lists, in order, under the console's own names. */
const KINDS: readonly { kind: FoundKind; heading: MessageKey }[] = [
  { kind: "team", heading: "console.menu.teams" },
  { kind: "person", heading: "console.menu.members" },
  { kind: "policy", heading: "console.kind.rules" },
  { kind: "bot", heading: "console.kind.bots" },
  { kind: "project", heading: "console.kind.projects" },
];

function typing(target: EventTarget | null): boolean {
  return (
    target instanceof HTMLElement &&
    (target.isContentEditable ||
      target.matches("input, textarea, select, [role='textbox']"))
  );
}

/**
 * The bar's search: the organization's members, teams and rules, and
 * what else garam finds by name, listed under the field. `/` goes to it.
 * On a phone it is a button that lays the field over the bar.
 */
export function ConsoleSearch({ org }: { org: string }) {
  const t = useTranslator();
  const router = useRouter();
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const [wide, setWide] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const { searching, search } = useObjectSearch(org, query);

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if (event.key !== "/" || event.metaKey || event.ctrlKey) return;
      if (event.altKey || typing(event.target)) return;
      if (document.querySelector('[role="alertdialog"]')) return;
      event.preventDefault();
      input.current?.focus();
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);
  // The phone's field is in the document only while it is open.
  useEffect(() => {
    if (wide) input.current?.focus();
  }, [wide]);

  const close = () => {
    setOpen(false);
    setWide(false);
    setQuery("");
    input.current?.blur();
  };
  const go = (href: string) => {
    close();
    router.push(orgHref(org, href));
  };
  const found =
    search?.status === "ok"
      ? KINDS.flatMap(({ kind, heading }) => {
          const group = search.found.find((one) => one.kind === kind);
          return group && group.objects.length > 0
            ? [{ kind, heading, objects: group.objects }]
            : [];
        })
      : [];
  const listed = open && query.trim() !== "";

  return (
    <>
      <button
        type="button"
        data-console-tool="search"
        aria-label={t("console.search.open")}
        onClick={() => setWide(true)}
      >
        <Search aria-hidden />
      </button>
      <Command
        shouldFilter={false}
        label={t("console.search")}
        data-console-search=""
        data-wide={wide || undefined}
        data-listed={listed || undefined}
        onKeyDown={(event) => {
          if (event.key === "Escape") close();
        }}
        onBlur={(event) => {
          if (event.currentTarget.contains(event.relatedTarget)) return;
          setOpen(false);
        }}
      >
        <div data-console-field="">
          <Search aria-hidden />
          <Command.Input
            ref={input}
            value={query}
            placeholder={t("console.search")}
            onFocus={() => setOpen(true)}
            onValueChange={(value) => {
              setQuery(value);
              setOpen(true);
            }}
          />
          <kbd aria-hidden>/</kbd>
        </div>
        <button
          type="button"
          data-console-tool="close"
          aria-label={t("console.search.close")}
          onClick={close}
        >
          <X aria-hidden />
        </button>
        {/* Kept when closed: the field names it as what it controls. */}
        <Command.List
          data-console-found=""
          hidden={!listed}
          // Keeps the focus in the field while a row is pressed.
          onMouseDown={(event) => event.preventDefault()}
        >
          {listed && (
            <>
              {found.map(({ kind, heading, objects }) => (
                <Command.Group key={kind} heading={t(heading)}>
                  {objects.map((object) => (
                    <Command.Item
                      key={object.grn}
                      value={object.grn}
                      onSelect={() =>
                        go(OBJECT_KIND[kind].open(object.identifier))
                      }
                    >
                      {kind === "person" && (
                        <span aria-hidden data-console-face="">
                          {personInitials(object.name)}
                        </span>
                      )}
                      <span>{object.name}</span>
                    </Command.Item>
                  ))}
                </Command.Group>
              ))}
              {found.length === 0 && (
                <p role="status">
                  {t(
                    searching
                      ? "console.search.reading"
                      : search?.status === "unanswered"
                        ? "console.search.failed"
                        : "console.search.none",
                  )}
                </p>
              )}
            </>
          )}
        </Command.List>
      </Command>
    </>
  );
}
