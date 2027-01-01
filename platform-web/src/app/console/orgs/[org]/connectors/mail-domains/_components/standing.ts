import type { StatusTone } from "@/components/status-dot";
import type { EmailDomain } from "@/features/orgs";
import type { MessageKey, Translate } from "@/lib/messages";

/**
 * How a domain stands, as its state and its records say together: a
 * connected one whose MX record is gone sends and does not receive, and
 * garam keeps it connected.
 */
export type Standing =
  | { kind: "pending" }
  | { kind: "blocked"; by: "value" | "mail" | "record" }
  | { kind: "connected"; receives: boolean }
  | { kind: "deaf"; found: "absent" | "wrong" }
  | { kind: "doubted" }
  | { kind: "stopped"; absent: number; wrong: number }
  | { kind: "ended" }
  | { kind: "unknown" };

/** How `domain` stands. */
export function standingOf(domain: EmailDomain): Standing {
  const records = domain.records ?? [];
  switch (domain.state) {
    case "pending":
      switch (domain.blockedBy) {
        case undefined:
          return { kind: "pending" };
        case "other_value":
          return { kind: "blocked", by: "value" };
        case "other_mail":
          return { kind: "blocked", by: "mail" };
        default:
          return { kind: "blocked", by: "record" };
      }
    case "connected": {
      const receives = domain.receives ?? false;
      const broken = records.find(
        (one) =>
          one.purpose === "receiving" &&
          (one.found === "absent" || one.found === "wrong"),
      );
      return receives && broken !== undefined
        ? { kind: "deaf", found: broken.found === "wrong" ? "wrong" : "absent" }
        : { kind: "connected", receives };
    }
    case "doubted":
      return { kind: "doubted" };
    case "stopped":
      return {
        kind: "stopped",
        absent: records.filter((one) => one.found === "absent").length,
        wrong: records.filter((one) => one.found === "wrong").length,
      };
    case "ended":
      return { kind: "ended" };
    default:
      return { kind: "unknown" };
  }
}

const TONE: Record<Standing["kind"], StatusTone> = {
  pending: "neutral",
  blocked: "warn",
  connected: "ok",
  deaf: "warn",
  doubted: "warn",
  stopped: "danger",
  ended: "neutral",
  unknown: "warn",
};

/** The one state a list says of a domain: a word and its tone. */
export const standingWord = (
  t: Translate,
  { kind }: Standing,
): { tone: StatusTone; word: string } => ({
  tone: TONE[kind],
  word: t(`mailDomains.state.${kind}`),
});

const BLOCKED = {
  value: "mailDomains.otherValue",
  mail: "mailDomains.otherMail",
  record: "mailDomains.otherRecord",
} as const satisfies Record<string, MessageKey>;

/**
 * What the domain's page says over its records. `domain` is its name as
 * a person reads it and `parent` what they manage it under.
 */
export function standingText(
  t: Translate,
  standing: Standing,
  { domain, parent, count }: { domain: string; parent: string; count: number },
): string {
  switch (standing.kind) {
    case "pending":
      return count === 1
        ? t("mailDomains.addOne", { parent })
        : t("mailDomains.add", { count, parent });
    case "blocked":
      return t(BLOCKED[standing.by], { domain, parent });
    case "connected":
      return t(
        standing.receives
          ? "mailDomains.connectedText"
          : "mailDomains.sendsOnly",
        { domain },
      );
    case "deaf":
      return t(
        standing.found === "wrong"
          ? "mailDomains.deafWrong"
          : "mailDomains.deafMissing",
        { parent },
      );
    case "doubted":
      return t("mailDomains.doubted");
    case "stopped": {
      const { absent, wrong } = standing;
      const broken = absent + wrong;
      if (broken === 0) return t("mailDomains.stoppedUnread", { domain });
      if (absent > 0 && wrong > 0) {
        return t("mailDomains.stoppedBoth", { count: broken, parent });
      }
      if (absent > 0) {
        return absent === 1
          ? t("mailDomains.stoppedMissingOne", { parent })
          : t("mailDomains.stoppedMissing", { count: absent, parent });
      }
      return wrong === 1
        ? t("mailDomains.stoppedWrongOne", { parent })
        : t("mailDomains.stoppedWrong", { count: wrong, parent });
    }
    case "ended":
      return t("mailDomains.endedText");
    case "unknown":
      return t("mailDomains.unknownText");
  }
}
