"use client";

import {
  EMPTY_MENU,
  type MenuOrder,
} from "@garam/design/cowork/tree/sections.ts";
import { useEffect, useSyncExternalStore } from "react";

import { changeMenu, readMenu } from "@/features/orgs/actions";

import { notifyFailure } from "./toasts";

/** The person's Cowork menu of one organization (ADR-0439). */
export type PersonMenu = MenuOrder & { favorites?: string[] };

// One menu per organization, so the menu's rows, the tree and a page's
// own button say the same of it.
const held = new Map<string, PersonMenu>();
const reading = new Map<string, Promise<void>>();
const changes = new Map<string, number>();
const listeners = new Set<() => void>();

function hold(org: string, menu: PersonMenu) {
  held.set(org, menu);
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

const said = (error: unknown) =>
  notifyFailure(error instanceof Error ? error.message : String(error));

function read(org: string): Promise<void> {
  let going = reading.get(org);
  if (!going) {
    const before = changes.get(org) ?? 0;
    going = readMenu(org)
      .then((reply) => {
        if (!reply.ok) return notifyFailure(reply.message);
        // A change made meanwhile is newer than what this read saw.
        if ((changes.get(org) ?? 0) === before) {
          hold(org, { ...EMPTY_MENU, ...reply.value });
        }
      }, said)
      .finally(() => reading.delete(org));
    reading.set(org, going);
  }
  return going;
}

/**
 * The menu, absent until read: a change made before that would replace a
 * list not seen. A change shows at once, and the menu is read again where
 * it was not kept.
 */
export function useCoworkMenu(org: string) {
  const menu = useSyncExternalStore(
    subscribe,
    () => held.get(org),
    () => undefined,
  );
  useEffect(() => void read(org), [org]);
  const change = (patch: Partial<PersonMenu>) => {
    const now = held.get(org);
    if (!now) return;
    changes.set(org, (changes.get(org) ?? 0) + 1);
    hold(org, { ...now, ...patch });
    const again = () => void read(org);
    changeMenu(org, patch).then(
      (reply) => {
        if (reply.ok) return;
        notifyFailure(reply.message);
        again();
      },
      (error: unknown) => {
        said(error);
        again();
      },
    );
  };
  return { menu, change };
}

/**
 * The person's favorites, the organization's pins until they have made
 * their own.
 */
export function favoritesOf(
  menu: PersonMenu | undefined,
  pins: { id: string }[],
): string[] {
  return menu?.favorites ?? pins.map((pin) => pin.id);
}
