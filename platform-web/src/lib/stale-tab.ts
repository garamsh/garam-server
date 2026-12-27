/**
 * A tab opened before a deploy still holds the old build's Server
 * Actions, and the new server refuses them. Next marks that answer with
 * a header; it is read here, on the one `fetch` every action goes
 * through, because a caller that catches the thrown
 * `UnrecognizedActionError` hides it, and one that does not loses its
 * form to the error boundary.
 *
 * The refused request is never sent again, and once one is refused the
 * tab sends no other action: what calls on a timer gets the same refusal
 * here without asking. The page is loaded anew where nothing written
 * would be lost, once in `ONCE_MS`: at once where the reader pressed for
 * the action, and otherwise as the tab is next returned to. Where
 * something would be lost the reader is offered the load and told so,
 * and a pressed action is left unanswered, so its form keeps what was
 * written.
 */

import { isAction } from "./whole-answers";

// The boxes whose words outlive a load: kept by this browser, or on a
// Cowork page, whose writing the page's port answers for.
const ANSWERED_FOR = "[data-draft-kept], [data-page-area] [contenteditable]";
/** Next's mark on the answer to an action it does not know. */
const NOT_FOUND = "x-nextjs-action-not-found";
const LOADED_AT = "garam-new-version-loaded-at";
// Longer than a rollout, while which old and new pods both answer.
const ONCE_MS = 10 * 60_000;
// A refusal this soon after a press, a submit or Enter is the reader's
// own act; any other comes from a timer, whose caller handles the failure.
const PRESSED_MS = 5_000;
// The fields whose value the reader did not write out.
const PICKED =
  /^(button|checkbox|color|hidden|image|radio|range|reset|search|submit)$/;

/**
 * What a screen holds that the server does not: nothing, writing that a
 * load brings back since this browser keeps it, or writing that a load
 * would lose.
 */
export type Held = "nothing" | "kept" | "unkept";

/** A screen's account of the writing only it knows of. */
export interface Writing {
  held: () => Promise<Held>;
  /** The words a load would lose, for the reader to copy. */
  words: () => string;
}

const writings = new Set<Writing>();

export function keepsWriting(writing: Writing) {
  writings.add(writing);
  return () => void writings.delete(writing);
}

/** `unsaved` where the offer must say that a load would lose writing. */
export type Offer = false | "version" | "unsaved";

let offered: Offer = false;
let pressed = -Infinity;
let words = () => "";

export const unsavedWords = () => words();

/**
 * Said before a read the reader did not ask for by itself: the press
 * before it, which opened the screen, is not taken for asking.
 */
export const unpressed = () => void (pressed = -Infinity);
const listeners = new Set<() => void>();

export function subscribeOffer(listener: () => void) {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

/** Whether the reader is being offered the new version. */
export const isOffered = () => offered;

export function setOffered(value: Offer) {
  offered = value;
  for (const listener of listeners) listener();
}

function writable(at: EventTarget | null): at is HTMLElement {
  if (at instanceof HTMLTextAreaElement) return true;
  if (at instanceof HTMLInputElement) return !PICKED.test(at.type);
  return at instanceof HTMLElement && at.isContentEditable;
}

function wordsOf(box: HTMLElement): string {
  return box instanceof HTMLInputElement || box instanceof HTMLTextAreaElement
    ? box.value
    : (box.textContent ?? "");
}

/** Loads the page anew, unless it was already done a short while ago. */
function loadOnce(load: () => void): boolean {
  try {
    const last = Number(sessionStorage.getItem(LOADED_AT));
    if (Date.now() - last < ONCE_MS) return false;
    sessionStorage.setItem(LOADED_AT, String(Date.now()));
  } catch {
    // Without a memory of the last load there is no telling a loop.
    return false;
  }
  load();
  return true;
}

/** Starts watching. */
export function watchForNewVersion(load = () => window.location.reload()) {
  const typed = new Set<HTMLElement>();
  unpressed();
  // An action left unanswered holds React's transitions, and a link
  // with them, so links load their pages from then on.
  let held = false;

  window.addEventListener(
    "input",
    (event) => {
      if (writable(event.target)) typed.add(event.target);
    },
    true,
  );
  const press = () => (pressed = Date.now());
  window.addEventListener("pointerdown", press, true);
  window.addEventListener("submit", press, true);
  window.addEventListener(
    "keydown",
    // Writing is no press: a timer's refusal would load the page under it.
    (event) => (event.key === "Enter" || event.key === " ") && press(),
    true,
  );
  window.addEventListener(
    "click",
    (event) => {
      if (!held || event.button !== 0) return;
      if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
        return;
      }
      const link = (event.target as Element).closest?.("a[href]");
      if (!(link instanceof HTMLAnchorElement)) return;
      if (link.target || link.hasAttribute("download")) return;
      if (link.origin !== window.location.origin) return;
      event.preventDefault();
      event.stopPropagation();
      window.location.assign(link.href);
    },
    true,
  );

  const boxes = () =>
    [...typed]
      .filter((box) => box.isConnected && !box.closest(ANSWERED_FOR))
      .map(wordsOf)
      .filter((text) => text.trim() !== "");
  words = () =>
    [...boxes(), ...[...writings].map((one) => one.words())]
      .filter((text) => text !== "")
      .join("\n\n");

  const lost = async () => {
    if (boxes().length > 0) return true;
    const each = await Promise.all([...writings].map((one) => one.held()));
    return each.includes("unkept");
  };
  // Loads where nothing is lost by it, and otherwise offers the load.
  const renew = async () => {
    const unsaved = await lost();
    if (unsaved || !loadOnce(load)) {
      setOffered(unsaved ? "unsaved" : "version");
    }
  };

  let outdated = false;
  // What a tab does that learns of the new version from no press.
  const retire = async () => {
    setOffered((await lost()) ? "unsaved" : "version");
    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState === "visible") void renew();
    });
  };

  const send = window.fetch.bind(window);
  window.fetch = async (input, init) => {
    const answer =
      outdated && isAction(init)
        ? new Response(null, { status: 404, headers: { [NOT_FOUND]: "1" } })
        : await send(input, init);
    if (answer.headers.get(NOT_FOUND) !== "1") return answer;
    const first = !outdated;
    outdated = true;
    if (Date.now() - pressed > PRESSED_MS) {
      if (first) void retire();
      return answer;
    }
    held = true;
    void renew();
    return new Promise<Response>(() => {});
  };
}
