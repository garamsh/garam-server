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

/**
 * A sentence of the catalogue with several elements set where its
 * `{slot}`s read, each slot by name. `text` is the sentence translated
 * with every slot left as `{slot}`; a slot `nodes` does not name stays as
 * written.
 */
export function withSlots(text: string, nodes: Record<string, ReactNode>) {
  const parts = text.split(/(\{\w+\})/);
  return (
    <Fragment>
      {parts.map((part, index) => {
        const name = /^\{(\w+)\}$/.exec(part)?.[1];
        return (
          <Fragment key={index}>
            {name !== undefined && name in nodes ? nodes[name] : part}
          </Fragment>
        );
      })}
    </Fragment>
  );
}
