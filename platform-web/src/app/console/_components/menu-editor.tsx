"use client";

import { ArrowDown, ArrowUp, Eye, EyeOff, GripVertical } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { Button } from "@garam/design/ui/button";
import { SidebarGroup } from "@garam/design/ui/sidebar";

import { moveEntry, type MenuPrefs } from "./menu-prefs";
import type { MenuEntry } from "./navigation";

/**
 * The menu while it is being edited: each entry can be dragged or moved
 * a step at a time, and hidden or shown. `entries` come in the order
 * `prefs` gives them. It takes the focus as it opens, and a move that
 * has nowhere to go stays focusable, so the keyboard is never dropped.
 */
export function MenuEditor({
  entries,
  prefs,
  onChange,
  onReset,
  onDone,
}: {
  entries: readonly MenuEntry[];
  prefs: MenuPrefs;
  onChange: (prefs: MenuPrefs) => void;
  onReset: () => void;
  onDone: () => void;
}) {
  const [dragged, setDragged] = useState<string | null>(null);
  const done = useRef<HTMLButtonElement>(null);
  useEffect(() => done.current?.focus(), []);

  // Positions are counted among the entries on screen, and applied to
  // the whole order, which also holds those this page does not offer.
  function move(id: string, to: number) {
    const neighbour = entries[to];
    if (!neighbour) return;
    onChange({
      ...prefs,
      order: moveEntry(prefs.order, id, prefs.order.indexOf(neighbour.id)),
    });
  }

  function toggle(id: string) {
    onChange({
      ...prefs,
      hidden: prefs.hidden.includes(id)
        ? prefs.hidden.filter((other) => other !== id)
        : [...prefs.hidden, id],
    });
  }

  return (
    <SidebarGroup className="gap-2">
      <ul aria-label="Edit menu" className="flex flex-col gap-1">
        {entries.map((entry, index) => {
          const hidden = prefs.hidden.includes(entry.id);
          const Visibility = hidden ? EyeOff : Eye;
          return (
            <li
              key={entry.id}
              draggable
              onDragStart={(event) => {
                // Firefox starts no drag without data.
                event.dataTransfer?.setData("text/plain", entry.id);
                setDragged(entry.id);
              }}
              onDragOver={(event) => event.preventDefault()}
              onDrop={(event) => {
                event.preventDefault();
                if (dragged) move(dragged, index);
                setDragged(null);
              }}
              onDragEnd={() => setDragged(null)}
              className="flex h-8 cursor-grab items-center gap-1 rounded-md pl-1 text-sm hover:bg-sidebar-accent"
            >
              <GripVertical
                aria-hidden
                className="size-4 shrink-0 text-muted-foreground"
              />
              <span
                className={
                  hidden
                    ? "min-w-0 flex-1 truncate text-muted-foreground"
                    : "min-w-0 flex-1 truncate"
                }
              >
                {entry.label}
              </span>
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                aria-label={`Move ${entry.label} up`}
                aria-disabled={index === 0}
                className="aria-disabled:opacity-50"
                onClick={() => move(entry.id, index - 1)}
              >
                <ArrowUp aria-hidden />
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                aria-label={`Move ${entry.label} down`}
                aria-disabled={index === entries.length - 1}
                className="aria-disabled:opacity-50"
                onClick={() => move(entry.id, index + 1)}
              >
                <ArrowDown aria-hidden />
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                aria-label={`${hidden ? "Show" : "Hide"} ${entry.label}`}
                onClick={() => toggle(entry.id)}
              >
                <Visibility aria-hidden />
              </Button>
            </li>
          );
        })}
      </ul>
      <div className="flex gap-2">
        <Button ref={done} type="button" size="sm" onClick={onDone}>
          Done
        </Button>
        <Button type="button" size="sm" variant="ghost" onClick={onReset}>
          Reset
        </Button>
      </div>
    </SidebarGroup>
  );
}
