"use server";

import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetchAuthenticated,
  parserFor,
} from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

/** What notifies the signed-in member (ADR-0280). */
export type Notifications = components["schemas"]["Notifications"];

/** One kind of notification a member turns on or off. */
export type NotificationKind = keyof Notifications;

const KINDS = ["chats", "handOffs", "faults", "email"] as const;

const PreferencesParser = parserFor<components["schemas"]["Preferences"]>()(
  z.object({
    notifications: z.object({
      chats: z.boolean(),
      handOffs: z.boolean(),
      faults: z.boolean(),
      email: z.boolean(),
    }),
    language: z.enum(["system", "en", "ko"]),
  }),
);

/**
 * What the platform said of the member's notifications. A refusal or an
 * API that did not answer is its own answer: the gear says it could not
 * read them rather than showing every kind off.
 */
export type NotificationsState =
  { status: "ok"; notifications: Notifications } | { status: "unavailable" };

async function settle(
  request: Promise<components["schemas"]["Preferences"]>,
): Promise<NotificationsState> {
  try {
    return { status: "ok", notifications: (await request).notifications };
  } catch (error) {
    if (
      error instanceof GaramUnreachableError ||
      error instanceof GaramApiError
    ) {
      return { status: "unavailable" };
    }
    throw error;
  }
}

/** The member's notification preferences, from `GET /me/preferences`. */
export async function readNotifications(): Promise<NotificationsState> {
  return settle(garamFetchAuthenticated("/me/preferences", PreferencesParser));
}

/**
 * Turns one kind on or off with `PATCH /me/preferences` and answers
 * what the platform now holds, so the gear shows what was kept and not
 * what was asked.
 */
export async function setNotification(
  kind: NotificationKind,
  on: boolean,
): Promise<NotificationsState> {
  if (!KINDS.includes(kind) || typeof on !== "boolean") {
    return { status: "unavailable" };
  }
  return settle(
    garamFetchAuthenticated("/me/preferences", PreferencesParser, {
      method: "PATCH",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        notifications: { [kind]: on },
      } satisfies components["schemas"]["PreferencesPatch"]),
    }),
  );
}
