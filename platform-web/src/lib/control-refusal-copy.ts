/**
 * The sentences a person reads when a hosted operator's control service
 * refuses a call or cannot be reached, and the one place they are
 * written. A refusal is matched by its HTTP status and the `kind` the
 * control service names, never by the English of its `message`, which
 * is written for the API's caller and never reaches a person.
 *
 * A known kind reads its sentence. A refusal naming no kind reads the
 * sentence for its status. Where the same kind or status means
 * something particular to an operation, that operation supplies the
 * sentence. Anything else reads one fixed sentence that says what to
 * try.
 */

import type { MessageKey, Translate } from "./messages";
import type { ControlOperation, ControlRefusal } from "./operation-authority";

/**
 * The refusal kinds the control service documents on the routes the
 * console calls: garam-agent-operator `docs/architecture/control.md`,
 * the table under "Each refusal has one status", at `8e1116933408`,
 * and `garam_contract_unsupported`, which `4a22cd3` (#298) added there.
 * The lifecycle, recovery and cutover kinds in that table are left
 * out: they answer routes the console does not call.
 */
export const CONTROL_REFUSAL_KINDS = [
  "invalid_api_key_ref",
  "embedding_required",
  "embedding_immutable",
  "garam_contract_unsupported",
] as const;
export type ControlRefusalKind = (typeof CONTROL_REFUSAL_KINDS)[number];

/** The words for where the control service did not answer. */
export const CONTROL_UNAVAILABLE = "control.unavailable" satisfies MessageKey;

/** The words for a refusal no entry maps. */
export const CONTROL_REFUSED = "control.refused" satisfies MessageKey;

/** The words for an answer outside the agreed wire. */
export const CONTROL_UNREADABLE = "control.unreadable" satisfies MessageKey;

const BY_KIND: Record<ControlRefusalKind, MessageKey> = {
  invalid_api_key_ref: "control.kind.invalid_api_key_ref",
  embedding_required: "control.kind.embedding_required",
  embedding_immutable: "control.kind.embedding_immutable",
  // Answered with 503, so the seam reads it as unavailable before its
  // kind is looked at; the sentence is the same either way.
  garam_contract_unsupported: CONTROL_UNAVAILABLE,
};

/** A refusal with no kind, keyed by its HTTP status. */
type StatusKey = `${number}`;

const BY_STATUS: Partial<Record<StatusKey, MessageKey>> = {
  "400": "control.status.400",
  "401": "control.status.401",
  "403": "control.status.403",
  "404": "control.status.404",
  "409": "control.status.409",
};

const BY_OPERATION: Partial<
  Record<
    ControlOperation,
    Partial<Record<ControlRefusalKind | StatusKey, MessageKey>>
  >
> = {
  // A create copies a published version, so what is wrong with its
  // model is fixed by publishing another version, not here.
  "iam:bot.create": {
    embedding_required: "control.create.embedding_required",
    invalid_api_key_ref: "control.create.invalid_api_key_ref",
    "403": "control.create.403",
    "404": "control.create.404",
    "409": "control.create.409",
  },
  "iam:bot-template.publish": {
    "400": "control.publish.400",
    "404": "control.publish.404",
    "409": "control.publish.409",
  },
  "iam:bot-template.read": {
    "404": "control.templateRead.404",
  },
  "iam:bot.execution-read": {
    "404": "control.execution.404",
  },
};

/** The kinds this file writes a sentence for. */
export const MAPPED_CONTROL_KINDS: readonly string[] = Object.keys(BY_KIND);

function isKnownKind(kind: string): kind is ControlRefusalKind {
  // Own keys only: a kind is server text, and `constructor` is a key
  // every object answers.
  return Object.hasOwn(BY_KIND, kind);
}

/**
 * The sentence for a control call that did not succeed, in the language
 * `t` words. A refusal garam's mint gave is garam's own sentence and is
 * shown as it came.
 */
export function controlFailureCopy(
  failure:
    { status: "unavailable" } | { status: "refused"; refusal: ControlRefusal },
  operation: ControlOperation,
  t: Translate,
): string {
  if (failure.status === "unavailable") return t(CONTROL_UNAVAILABLE);
  const { refusal } = failure;
  switch (refusal.source) {
    case "mint":
      return refusal.sentence;
    case "unreadable":
      return t(CONTROL_UNREADABLE);
    case "control": {
      const byOperation = BY_OPERATION[operation] ?? {};
      if (refusal.kind !== null) {
        if (!isKnownKind(refusal.kind)) return t(CONTROL_REFUSED);
        return t(byOperation[refusal.kind] ?? BY_KIND[refusal.kind]);
      }
      const key: StatusKey = `${refusal.status}`;
      return t(byOperation[key] ?? BY_STATUS[key] ?? CONTROL_REFUSED);
    }
  }
}
