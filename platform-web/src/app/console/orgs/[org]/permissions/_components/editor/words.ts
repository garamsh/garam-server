// The sentences and chip labels the choices are said in.
import type { MessageKey, Translate } from "@/lib/messages";

import type { Choices, EditorNames, Target } from "./model";

/** A name a message catalogue may hold, or the identifier itself. */
function wordOr(t: Translate, key: string, fallback: string): string {
  const word = t(key as MessageKey);
  return word === key ? fallback : word;
}

export function actionLabel(t: Translate, action: string): string {
  return wordOr(t, `permissions.action.${action}`, action);
}

export function keyLabel(t: Translate, key: string): string {
  return wordOr(t, `permissions.editor.key.${key}`, key);
}

function nameOf(names: EditorNames, grn: string): string {
  if (grn === names.org.grn) return names.org.name;
  const all = [
    ...names.members,
    ...names.teams,
    ...names.bots,
    ...names.projects,
    ...names.installations,
    ...names.operators,
    ...names.clusters,
  ];
  // A thing no list names is said by its identifier, shortened, never
  // left out.
  return all.find((one) => one.grn === grn)?.name ?? shortId(grn);
}

const LONGEST_ID = 24;

/** The last part of an identifier, which typed text may malform. */
function shortId(grn: string): string {
  const id = grn.slice(grn.lastIndexOf("/") + 1);
  return id.length <= LONGEST_ID ? id : `${id.slice(0, LONGEST_ID - 1)}…`;
}

/** An entity type as a person says many of it, or as the code writes it. */
function kindLabel(t: Translate, kind: string): string {
  return wordOr(t, `permissions.editor.kind.${kind}`, kind);
}

/** One item of who or of where, as its chip says it. */
export function targetLabel(
  t: Translate,
  names: EditorNames,
  part: "who" | "where",
  target: Target,
): string {
  if (target.entity) return nameOf(names, target.entity.grn);
  if (!target.within) return kindLabel(t, target.kind ?? "");
  const name = nameOf(names, target.within.grn);
  if (!target.kind) {
    return t(
      part === "who"
        ? "permissions.editor.membersOf"
        : "permissions.editor.allIn",
      { name },
    );
  }
  return t("permissions.editor.kindIn", {
    name,
    kind:
      target.within.type === "Iam::OrgMembers" && target.kind === "Iam::User"
        ? t("permissions.editor.memberKind")
        : kindLabel(t, target.kind),
  });
}

/** What a policy says in one sentence, made from its choices. */
export function describe(
  t: Translate,
  names: EditorNames,
  kind: "permit" | "guardrail",
  choices: Choices,
): string {
  const list = (items: string[], open: MessageKey) =>
    items.length === 0 ? t(open) : items.join(", ");
  const sentence = t(`permissions.editor.sentence.${kind}`, {
    who: list(
      choices.who.map((one) => targetLabel(t, names, "who", one)),
      "permissions.editor.anyone",
    ),
    actions: list(
      choices.actions.map((one) => actionLabel(t, one)),
      "permissions.editor.anything",
    ),
    where: list(
      choices.where.map((one) => targetLabel(t, names, "where", one)),
      "permissions.editor.anywhere",
    ),
  });
  if (choices.when.length === 0) return sentence;
  const when = choices.when
    .map((one) => `${keyLabel(t, one.key)} = ${one.value}`)
    .join(` ${t("permissions.editor.and")} `);
  return `${sentence} ${t("permissions.editor.whenAll", { when })}`;
}
