import Link from "next/link";

import type { CoworkNode, CoworkPerson } from "@/features/orgs";
import type { Translate } from "@/lib/messages";
import { Markdown } from "@/components/markdown";
import {
  ReferenceChip,
  chipLabel,
  referenceChipClass,
} from "@garam/design/components/reference-text";
import type { Reference } from "@garam/design/lib/references";

import { coworkHref } from "../../../../_components/cowork/types";

/**
 * A reference as a chip (ADR-0298): a page links to it, named as the
 * tree names it now, and someone mentioned is named as the organization
 * does; one neither knows keeps the name written.
 */
function chipOf(
  org: string,
  nodes: readonly CoworkNode[],
  people: readonly CoworkPerson[],
) {
  function Chip(reference: Reference) {
    if (reference.kind === "person") {
      const who = people.find((p) => p.id === reference.id);
      return <ReferenceChip kind="person" name={who?.name || reference.name} />;
    }
    const node = nodes.find((n) => n.id === reference.id);
    if (!node) return <ReferenceChip kind="node" name={reference.name} />;
    return (
      <Link
        href={coworkHref(org, node.id)}
        className={`${referenceChipClass("node")} hover:underline`}
      >
        {chipLabel("node", node.name)}
      </Link>
    );
  }
  return Chip;
}

/**
 * A node's body, drawn from its Markdown as the desktop draws it, its
 * `#` links and `@` mentions drawn as chips.
 */
export function BodyText({
  org,
  body,
  nodes,
  people,
}: {
  org: string;
  body: string;
  nodes: readonly CoworkNode[];
  people: readonly CoworkPerson[];
}) {
  return (
    <div className="overflow-x-auto text-[0.90625rem] leading-[1.65]">
      <Markdown text={body} chip={chipOf(org, nodes, people)} />
    </div>
  );
}

/** What links a node: each node whose body links it, as a chip. */
export function Backlinks({
  org,
  nodes,
  t,
}: {
  org: string;
  nodes: readonly CoworkNode[] | undefined;
  t: Translate;
}) {
  if (nodes === undefined) return null;
  return (
    <section
      aria-label={t("cowork.backlinks")}
      className="flex flex-wrap items-center gap-2 text-sm"
    >
      <h2 className="text-muted-foreground">{t("cowork.backlinks")}</h2>
      {nodes.length === 0 ? (
        <span className="text-muted-foreground">{t("cowork.noBacklinks")}</span>
      ) : (
        nodes.map((node) => (
          <Link
            key={node.id}
            href={coworkHref(org, node.id)}
            className={`${referenceChipClass("node")} hover:underline`}
          >
            {chipLabel("node", node.name)}
          </Link>
        ))
      )}
    </section>
  );
}
