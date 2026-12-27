/**
 * A tab opened before a deploy still holds the old build's Server
 * Actions, and the new server refuses them. Next marks that answer with
 * a header; it is read here, on the one `fetch` every action goes
 * through, because a caller that catches the thrown
 * `UnrecognizedActionError` hides it, and one that does not loses its
 * form to the error boundary.
 *
 * The refused request is never sent again. The page is loaded anew
 * where nothing typed would be lost, once in `ONCE_MS`; otherwise the
 * reader is offered the load and the action is left unanswered, so the
 * form keeps what was written.
 */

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

let offered = false;
let pressed = -Infinity;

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

export function setOffered(value: boolean) {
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

/**
 * Starts watching. A box inside `[data-draft-kept]` keeps its words in
 * this browser, so loading anew loses none of them.
 */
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

  const unkept = () =>
    [...typed].some(
      (box) =>
        box.isConnected &&
        !box.closest("[data-draft-kept]") &&
        wordsOf(box).trim() !== "",
    );

  const send = window.fetch.bind(window);
  window.fetch = async (input, init) => {
    const answer = await send(input, init);
    if (answer.headers.get(NOT_FOUND) !== "1") return answer;
    if (Date.now() - pressed > PRESSED_MS) return answer;
    held = true;
    if (unkept() || !loadOnce(load)) setOffered(true);
    return new Promise<Response>(() => {});
  };
}
