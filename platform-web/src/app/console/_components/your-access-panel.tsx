"use client";

import { MemberMark } from "@/components/member-mark";
import { StatusDot } from "@/components/status-dot";
import { slugFromGrn } from "@/lib/grn";
import type { Translate } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

import { grantLines, type GrantLine } from "./access-reading";
import { Section } from "./section";
import type { Holders, Reading } from "./your-access";

/** "A", "A and B", "A, B and C", joined in the reader's language. */
function listed(t: Translate, labels: readonly string[]): string {
  return labels.length < 2
    ? labels.join("")
    : `${labels.slice(0, -1).join(", ")}${t("shared.and")}${labels.at(-1)}`;
}

/**
 * One grant line as a sentence of the reader's language. A policy the
 * ground names without a name to show is named for what it is instead.
 */
function grantSentence(t: Translate, line: GrantLine): string {
  return t(line.key, {
    ...line.values,
    policy: line.values?.policy ?? t("console.access.policyOther"),
  });
}

/** Who else holds a denied action, in a sentence's worth of names. */
function HoldersLine({ holders }: { holders: Holders }) {
  const t = useTranslator();
  if (holders === null || holders.status === "forbidden") {
    return <p>{t("console.access.holdersForbidden")}</p>;
  }
  if (holders.holders.length === 0) {
    return (
      <p>
        {holders.more
          ? t("console.access.noneFirstFifty")
          : t("console.access.none")}
      </p>
    );
  }
  return (
    <div className="flex flex-col gap-1.5">
      <p>{t("console.access.whoCan")}</p>
      <ul className="flex flex-wrap gap-x-4 gap-y-1.5">
        {holders.holders.map((holder) => {
          const name =
            holder.type === "user"
              ? (holder.nickname ?? t("console.access.unnamed"))
              : slugFromGrn(holder.grn);
          return (
            <li key={holder.grn} className="flex items-center gap-1.5">
              <MemberMark
                kind={holder.type === "user" ? "person" : "agent"}
                grn={holder.grn}
                name={name}
                size={20}
              />
              <span className={holder.type === "bot" ? "font-mono" : ""}>
                {name}
              </span>
            </li>
          );
        })}
        {holders.more && (
          <li className="text-muted-foreground">
            {t("console.access.andMore")}
          </li>
        )}
      </ul>
    </div>
  );
}

/**
 * The grounds the policy service named for an action, read from the
 * organization down. A denied action names the permission it lacks, and
 * beside it any guardrail that forbade it; the reason it is inactive is
 * said once, beside the inactive control, and not repeated here
 * (ADR-0116).
 */
function Grant({ reading }: { reading: Reading }) {
  const t = useTranslator();
  const { explanation } = reading;
  const lines =
    explanation?.basis === "policy-service"
      ? grantLines(explanation.grounds)
      : [];
  const denied = reading.permission === "denied";
  // The grounds are the policy service's, so what they did is its
  // decision, not the check's.
  const forbidden = explanation?.decision === "deny";
  return (
    <>
      {denied && (
        <p>
          {t("console.access.missing")}
          <code className="font-mono text-xs">
            {reading.action.check.action}
          </code>
        </p>
      )}
      {lines.length > 0 && (
        <ol className="flex flex-col gap-1">
          {lines.map((line, index) => (
            <li key={index}>
              {forbidden ? t("console.access.deniedBy") : ""}
              {grantSentence(t, line)}
              {line.detail !== undefined && (
                <pre className="mt-1 overflow-x-auto font-mono text-xs">
                  {line.detail}
                </pre>
              )}
            </li>
          ))}
        </ol>
      )}
    </>
  );
}

const STATUS = {
  allowed: { tone: "ok", label: "console.access.allowed" },
  denied: { tone: "danger", label: "console.access.denied" },
  unknown: { tone: "neutral", label: "console.access.unknown" },
} as const;

/**
 * Your access (ADR-0113): one line saying what the caller may not do
 * on this object, and behind an expander (ADR-0116) the grant behind
 * each action, asked of garam's policy service rather than inferred from
 * a role, with who holds a denied one. An explanation that failed
 * leaves the check's answer standing.
 *
 * It words itself through the catalogue, so it reads the page's
 * language from context and is a client component; the reads behind it
 * stay on the server, in `your-access.tsx`.
 */
export function YourAccess({ readings }: { readings: readonly Reading[] }) {
  const t = useTranslator();
  const denied = readings
    .filter((reading) => reading.permission === "denied")
    .map((reading) => reading.action.label.toLowerCase());
  return (
    <Section title={t("console.access.title")} region>
      <p className="text-muted-foreground">
        {denied.length === 0
          ? t("console.access.everything")
          : t("console.access.cannot", { what: listed(t, denied) })}
      </p>
      <details className="group rounded-xl border">
        <summary className="cursor-pointer rounded-xl px-4 py-2.5 font-medium outline-none focus-visible:ring-3 focus-visible:ring-ring/50">
          {t("console.access.details")}
        </summary>
        <ul className="flex flex-col divide-y border-t">
          {readings.map((reading) => (
            <li
              key={reading.action.label}
              className="flex flex-col gap-2 px-4 py-3"
            >
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <span className="font-medium">{reading.action.label}</span>
                <StatusDot
                  tone={STATUS[reading.permission].tone}
                  label={t(STATUS[reading.permission].label)}
                  className="sm:ml-auto"
                />
              </div>
              <div className="flex flex-col gap-2 text-muted-foreground">
                <Grant reading={reading} />
                {reading.holders !== undefined && (
                  <HoldersLine holders={reading.holders} />
                )}
              </div>
            </li>
          ))}
        </ul>
      </details>
    </Section>
  );
}
