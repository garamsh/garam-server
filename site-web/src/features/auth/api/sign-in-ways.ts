import { z } from "zod";

import { garamFetch, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import type { SignInKind } from "../kinds";
import { signedInHeaders } from "./sign-in-request";

type Ways = components["schemas"]["SignInWays"];

/** One way the signed-in person signs in (garam ADR-0462). */
export type SignInWay = components["schemas"]["SignInWay"];

const WaysParser = parserFor<Ways>()(
  z.object({
    ways: z.array(
      z.object({
        // Any string is a kind: one added later has a general name.
        kind: z.custom<SignInKind>((kind) => typeof kind === "string"),
        addedAt: z.string(),
        current: z.boolean(),
      }),
    ),
    address: z.string().optional(),
  }),
);

const SessionParser = z.object({
  createdAt: z.string(),
  current: z.boolean(),
});

/** How long after a sign-in its person changes their ways. */
const FRESH_SIGN_IN_MS = 10 * 60 * 1000;

/**
 * The ways of the signed-in person, the address they signed in with where
 * the browser still holds it, and for how many milliseconds more this
 * sign-in may change the ways, since the browser's own clock can be wrong.
 * garam decides that last one by itself; the page asks for a new sign-in
 * before it sends anybody to a provider for nothing.
 */
export async function listMySignIns(): Promise<
  Ways & { changeableFor: number }
> {
  const headers = await signedInHeaders();
  const [ways, sessions] = await Promise.all([
    garamFetch("/me/sign-ins", WaysParser, { headers }),
    garamFetch("/me/sessions", z.array(SessionParser), { headers }),
  ]);
  const current = sessions.find((session) => session.current);
  return {
    ...ways,
    changeableFor:
      current === undefined
        ? 0
        : Date.parse(current.createdAt) + FRESH_SIGN_IN_MS - Date.now(),
  };
}
