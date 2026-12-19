/**
 * The sentences a person reads when garam refuses a request or cannot
 * be reached, and the one place they are written: the message
 * catalogue, worded through `t`. A refusal is matched by the fields
 * `api/openapi.yaml` gives every error a stable meaning — the HTTP
 * status and the `kind` beside it — never by the English of `message`,
 * which garam may reword at any release.
 *
 * A refusal carrying a `reason` garam documents reads that reason's
 * sentence first: it names the rule that refused, which the status and
 * kind cannot. Where the same status and kind mean different things to
 * different operations, the operation that asked supplies the sentence.
 * What no entry covers falls through to a generic sentence that quotes
 * the server's text, so an unmapped refusal still says something true.
 *
 * The English text is the platform SDK's own sentences word for word
 * (its `refusal-copy.ts`), so the rendered copy is unchanged by the
 * move into the catalogue.
 */

import type { MessageKey, Translate } from "./messages";

/**
 * An error answer as the seam received it. `reason` and `path` are the
 * optional stable code and JSON Pointer `api/openapi.yaml`
 * `Error` carries where the kind alone does not say which refusal it
 * was.
 */
export type RefusalAnswer = {
  status: number;
  kind: string;
  message: string;
  reason?: string;
  path?: string;
};

/**
 * The operations whose refusals read differently from the generic ones.
 * An operation not listed here takes the generic sentences only.
 */
export type RefusalOperation =
  | "acceptInvitation"
  | "registerPassword"
  | "decideDeviceCode"
  | "revokeSession"
  | "placeOrder";

/** `status kind`, the stable pair a refusal is matched by. */
type RefusalKey = `${number} ${string}`;

/** The words for a refusal no entry maps. */
export const REFUSAL_UNMAPPED = "console.refusal.unmapped" satisfies MessageKey;

const BY_OPERATION: Record<
  RefusalOperation,
  Partial<Record<RefusalKey, MessageKey>>
> = {
  decideDeviceCode: {
    "404 not_found": "console.refusal.deviceCode.invalid",
  },
  revokeSession: {
    "404 not_found": "console.refusal.session.ended",
  },
  // garam answers an order past a limit with 429 for two reasons the
  // status and kind do not tell apart: the maker takes no more orders
  // from the person today, or no more this month, or its bots have spent
  // the month's hours. The maker sets each.
  placeOrder: {
    "429 resource_exhausted": "console.refusal.order.limited",
  },
  acceptInvitation: {
    "404 not_found": "console.refusal.invitation.notFound",
    "409 failed_precondition": "console.refusal.invitation.spent",
    "409 already_exists": "console.refusal.invitation.alreadyMember",
  },
  registerPassword: {
    "404 not_found": "console.refusal.invitation.notFound",
    "409 failed_precondition": "console.refusal.invitation.spent",
    "409 already_exists": "console.refusal.register.usernameTaken",
  },
};

const GENERIC: Partial<Record<RefusalKey, MessageKey>> = {
  "401 unauthenticated": "console.refusal.unauthenticated",
  "403 permission_denied": "console.refusal.permissionDenied",
  "404 not_found": "console.refusal.notFound",
  "409 already_exists": "console.refusal.alreadyExists",
  "429 resource_exhausted": "console.refusal.tooManyRequests",
};

/**
 * The sentence each documented reason reads as. A reason garam adds
 * later and the catalogue does not know is read by its status and kind
 * instead.
 */
const BY_REASON: Record<string, MessageKey> = {
  change_not_applied: "console.refusal.reason.change_not_applied",
  change_refused: "console.refusal.reason.change_refused",
  invitation_accepted: "console.refusal.reason.invitation_accepted",
  invitation_expired: "console.refusal.reason.invitation_expired",
  key_issuance_unconfigured: "console.refusal.reason.key_issuance_unconfigured",
  last_owner: "console.refusal.reason.last_owner",
  no_model_route: "console.refusal.reason.no_model_route",
  plugins_unsupported: "console.refusal.reason.plugins_unsupported",
};

/** The reasons this file writes a sentence for. */
export const MAPPED_REASONS: readonly string[] = Object.keys(BY_REASON);

/**
 * Documented reasons this file reads by status and kind on purpose.
 * None today; a code goes here, with why, rather than being missed.
 */
export const UNMAPPED_REASONS: readonly string[] = [];

/** The sentence for a refusal garam answered with, in `t`'s language. */
export function refusalCopy(
  answer: RefusalAnswer,
  operation: RefusalOperation | undefined,
  t: Translate,
): string {
  // Own keys only: a reason is server text, and `constructor` is a key
  // every object answers.
  const byReason =
    answer.reason !== undefined && Object.hasOwn(BY_REASON, answer.reason)
      ? BY_REASON[answer.reason]
      : undefined;
  if (byReason !== undefined) return t(byReason);
  const key: RefusalKey = `${answer.status} ${answer.kind}`;
  const mapped =
    (operation === undefined ? undefined : BY_OPERATION[operation][key]) ??
    GENERIC[key];
  if (mapped !== undefined) return t(mapped);
  return t(REFUSAL_UNMAPPED, { message: answer.message });
}
