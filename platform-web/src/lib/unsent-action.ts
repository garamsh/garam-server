import { unstable_rethrow } from "next/navigation";

import { isLocale } from "@/lib/locale";
import { translator, type MessageKey } from "@/lib/messages";

/**
 * What a dialog says when garam's answer never arrived (#1631), in the
 * language the page was drawn in: the document's `lang`, which the root
 * layout sets from the request. The write may have landed before a proxy
 * gave up, so the sentence claims neither. Browser only: it answers
 * English where there is no document.
 */
export function unsentCopy(key: MessageKey = "shared.unsent"): string {
  const lang =
    typeof document === "undefined" ? "" : document.documentElement.lang;
  return translator(isLocale(lang) ? lang : "en")(key);
}

/**
 * Whether a Server Action call ended with no answer from garam: the
 * action's own request was answered by something else, as a 503 from a
 * proxy in front of the console is, or its connection dropped. garam
 * may still have committed the write. Next.js rejects such a call with
 * no result to render. Its own navigation (a redirect, a not-found) is
 * rethrown by `unstable_rethrow`, and an error the action threw on the
 * server carries a `digest`; both stay throws, the second for
 * `error.tsx` (`docs/convention/stack-nextjs.md` §7).
 */
export function isUnsent(error: unknown): boolean {
  unstable_rethrow(error);
  return !(error instanceof Error && "digest" in error);
}

/**
 * `action`, answering a call garam's answer never came back from as a
 * refusal the dialog renders, instead of a rejection that unmounts it.
 * `more` is what a form's own refusal says besides, such as where.
 */
export function refuseUnsent<S, P, E extends object = object>(
  action: (state: S, payload: P) => Promise<S>,
  message: MessageKey = "shared.unsent",
  more?: E,
): (
  state: S,
  payload: P,
) => Promise<S | ({ status: "error"; message: string } & E)> {
  return async (state, payload) => {
    try {
      return await action(state, payload);
    } catch (error) {
      if (!isUnsent(error)) throw error;
      return {
        ...(more as E),
        status: "error",
        message: unsentCopy(message),
      };
    }
  };
}

/**
 * For an action a screen calls itself, inside a transition, where a
 * rejection would take the whole screen: a call that was never answered
 * resolves to `otherwise`, and every other throw stays one.
 */
export function orElse<T, F>(call: Promise<T>, otherwise: F): Promise<T | F> {
  return Promise.resolve(call).catch((error: unknown) => {
    if (!isUnsent(error)) throw error;
    return otherwise;
  });
}

/** `orElse` for an action that answers its refusals. */
export function orRefusal<T>(call: Promise<T>) {
  return orElse(call, { status: "error" as const, message: unsentCopy() });
}
