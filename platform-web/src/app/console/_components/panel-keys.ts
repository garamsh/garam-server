import { useEffect, useRef } from "react";

/**
 * What the keyboard does with a panel beside a screen: the panel takes
 * focus as it opens, and Escape closes it, unless something over it (a
 * menu, a dialog) took the key first: those prevent its default as they
 * close, and a key that ends an input method's composition is theirs
 * too.
 */
export function usePanelKeys(onClose: () => void) {
  const panel = useRef<HTMLElement>(null);
  const close = useRef(onClose);
  useEffect(() => {
    close.current = onClose;
  });
  useEffect(() => {
    panel.current?.focus();
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      if (event.isComposing || event.keyCode === 229) return;
      // An Escape in a field is the field's, as on the desktop.
      const from = event.target;
      if (
        from instanceof HTMLElement &&
        from.closest("input, textarea, select, [contenteditable]")
      ) {
        return;
      }
      close.current();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);
  return panel;
}
