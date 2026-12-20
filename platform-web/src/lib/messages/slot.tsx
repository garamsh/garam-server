import { Fragment, type ReactNode } from "react";

/**
 * A sentence of the catalogue with one element set where its `{slot}`
 * reads: the word order is the language's, so the element sits where the
 * sentence puts it. `text` is the sentence translated with the slot left
 * as `{slot}`.
 */
export function withSlot(text: string, slot: string, node: ReactNode) {
  const marker = `{${slot}}`;
  const at = text.indexOf(marker);
  if (at === -1) return text;
  return (
    <Fragment>
      {text.slice(0, at)}
      {node}
      {text.slice(at + marker.length)}
    </Fragment>
  );
}
