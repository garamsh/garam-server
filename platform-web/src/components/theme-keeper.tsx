"use client";

import { useEffect } from "react";

import { applyTheme } from "@garam/design/lib/theme";

/**
 * Applies the stored theme again once React has drawn the document.
 * The head's theme script sets the class before hydration, but a page
 * React draws on the client from the root, as a not-found answer is,
 * renders `<html>` with the layout's class alone and drops it; this
 * puts it back, so such a page is not drawn light in a dark console.
 */
export function ThemeKeeper() {
  useEffect(() => {
    applyTheme();
  }, []);
  return null;
}
