import "@testing-library/jest-dom/vitest";

import { configure } from "@testing-library/react";
import { afterEach, vi } from "vitest";

// jsdom ships no `matchMedia`; the sidebar's breakpoint hook needs one.
vi.stubGlobal("matchMedia", (query: string) => ({
  matches: false,
  media: query,
  addEventListener: () => {},
  removeEventListener: () => {},
}));

// jsdom implements neither pointer capture nor `scrollIntoView`; the
// Radix menu and select primitives call both while opening.
Element.prototype.hasPointerCapture = () => false;
Element.prototype.setPointerCapture = () => {};
Element.prototype.releasePointerCapture = () => {};
Element.prototype.scrollIntoView = () => {};

// Nor boxes of a range, by which the menu after @ is placed at the
// caret.
Range.prototype.getClientRects = () => [] as unknown as DOMRectList;
Range.prototype.getBoundingClientRect = () => new DOMRect();

// jsdom lays nothing out; the marks of comments only need a
// `ResizeObserver` to exist.
vi.stubGlobal(
  "ResizeObserver",
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

// A wait gives up with its test, at Vitest's 5 s per-test budget, which
// the worker count is sized against (#1528), rather than at Testing
// Library's own 1 s. Each wait is for a condition its test needs, and
// on a starved host the slowest took 0.9 to 1.8 s on one CPU (#1551):
// a second, shorter clock inside the test's own measured the host.
configure({ asyncUtilTimeout: 5_000 });

// jsdom says the window is never focused, and a notice counts none of
// its time away from the person.
document.hasFocus = () => true;

// A screen keeps what it shows in the address, which the next case is
// not to open at.
afterEach(() => window.history.replaceState(null, "", "/"));
