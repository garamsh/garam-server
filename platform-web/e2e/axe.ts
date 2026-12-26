import AxeBuilder from "@axe-core/playwright";
import { expect, type Page } from "@playwright/test";

/** The WCAG levels the console is held to. */
const WCAG = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];

/**
 * Holds every element at its end state while axe reads it. A control
 * that becomes enabled during a scan still shows the colours it is
 * transitioning from, so its contrast would be measured between two
 * states rather than in either (#1415). Cancelling a running
 * transition puts its property at the value it was moving to.
 */
const STILL =
  "*, *::before, *::after { transition: none !important; animation: none !important; }";

/**
 * Runs axe over the page, or over the parts `include` selects, and
 * returns each violation as rule id and the nodes it found, which is
 * what a failing assertion should print. Nothing moves while it runs.
 */
export async function axeViolations(
  page: Page,
  include: readonly string[] = [],
): Promise<{ id: string; nodes: string[] }[]> {
  // A client-side navigation commits the page before Next.js adds its
  // <title>, and a scan started in between reports the page untitled
  // (#1440). Every page here has a title, so the scan waits for it.
  await expect.poll(() => page.title()).not.toBe("");
  let builder = new AxeBuilder({ page }).withTags(WCAG);
  for (const selector of include) builder = builder.include(selector);
  const still = await page.addStyleTag({ content: STILL });
  try {
    const { violations } = await builder.analyze();
    return violations.map((violation) => ({
      id: violation.id,
      nodes: violation.nodes.map((node) => node.target.join(" ")),
    }));
  } finally {
    await still.evaluate((sheet) => {
      if (!(sheet instanceof Element)) throw new Error("not a style tag");
      sheet.remove();
    });
  }
}

/** Starts every page the test opens in the theme given. */
export async function useTheme(page: Page, theme: "light" | "dark") {
  await page.addInitScript((value) => {
    window.localStorage.setItem("garam-theme", value);
  }, theme);
}

/** What this file reads of React's own tree. */
type Fiber = {
  child: Fiber | null;
  sibling: Fiber | null;
  memoizedState: unknown;
};

/**
 * Waits until no streamed part is left out of place. A page the server
 * streams arrives with its suspended parts in a hidden `<div id="S:n">`
 * at the end of the body, and a script moves each into place once it
 * has run. A load is over before that: for a moment the text on screen
 * is in the document twice, which a strict locator reports as two
 * elements, and for another moment only the hidden copy holds it. A
 * part with no text stays in the body, as it does on a page not found.
 */
export async function expectStreamed(page: Page) {
  await page.waitForFunction(() =>
    Array.from(document.querySelectorAll('div[hidden][id^="S:"]')).every(
      (part) => (part.textContent ?? "").trim() === "",
    ),
  );
}

/**
 * Waits until React has hydrated the page, so a key or a click that
 * follows is heard. The document is marked first, and each `<Suspense>`
 * part hydrates on its own after that: the command palette listens for
 * its keys from one that draws nothing, which leaves no element to wait
 * for. So this reads React's tree and waits until neither the root nor
 * any part of it is left as the server sent it. React marks the
 * document before its first commit, when the root holds nothing yet.
 *
 * It waits for the streamed parts too, for a load the app made itself,
 * which no `goto` or `reload` of the test's waited on.
 */
export async function expectHydrated(page: Page) {
  await page.waitForFunction(() => {
    const key = Object.keys(document).find((name) =>
      name.startsWith("__reactContainer"),
    );
    if (key === undefined) return false;
    const root = (
      document as unknown as Record<string, { stateNode: { current: Fiber } }>
    )[key]!;
    const left: Fiber[] = [root.stateNode.current];
    for (let fiber = left.pop(); fiber; fiber = left.pop()) {
      const state = fiber.memoizedState;
      if (
        typeof state === "object" &&
        state !== null &&
        (("isDehydrated" in state && state.isDehydrated) ||
          ("dehydrated" in state && state.dehydrated !== null))
      )
        return false;
      if (fiber.sibling) left.push(fiber.sibling);
      if (fiber.child) left.push(fiber.child);
    }
    return true;
  });
  await expectStreamed(page);
}
