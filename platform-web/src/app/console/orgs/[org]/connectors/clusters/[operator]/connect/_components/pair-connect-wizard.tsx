"use client";

import { ArrowRight, KeyRound } from "lucide-react";
import Link from "next/link";
import { useState, useTransition } from "react";

import { Banner } from "@garam/design/components/banner";
import { CopyField } from "@/components/copy-field";
import { Refusal } from "@garam/design/components/refusal";
import { SecretReveal } from "@/components/secret-reveal";
import { StatusDot } from "@/components/status-dot";
import { Time } from "@/components/time";
import { Button } from "@garam/design/ui/button";
import {
  issueOperatorKey,
  type IssueOperatorKeyState,
} from "@/features/orgs/actions";
import type { OperatorKey } from "@/features/orgs";
import type { Translate } from "@/lib/messages";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { withSlot } from "@/lib/messages/slot";
import { orRefusal } from "@/lib/unsent-action";

import { RefusedRead } from "../../../../../../../_components/refused-read";
import { WizardPage } from "../../../../../../../_components/templates/wizard-page";
import { liveKeys } from "../../../_components/operator-status";
import {
  CodeBlock,
  ORDER,
  placementNote,
  useRefreshWhileVisible,
  type ConnectStep,
} from "./connect-wizard";
import { secretSnippet, type Identity } from "./secret-snippet";

/** One of the Operator's two identities, as garam holds it. */
export type PairIdentity = {
  /** The identity's identifier, its route segment. */
  operator: string;
  name: string;
  /** Its client_id; absent where it was not read. */
  clientId: string | undefined;
  keys: OperatorKey[];
};

type Issued = Extract<IssueOperatorKeyState, { status: "issued" }>;

const ROLES: readonly Identity[] = ["manager", "control"];

/** The single setup's steps, each for two keys. */
function pairSteps(t: Translate) {
  return [
    {
      id: "register",
      title: t("places.connect.step.register"),
      description: t("places.connect.pair.step.registerBody"),
    },
    {
      id: "issue",
      title: t("places.connect.pair.step.issue"),
      description: t("places.connect.pair.step.issueBody"),
    },
    {
      id: "place",
      title: t("places.connect.pair.step.place"),
      description: t("places.connect.pair.step.placeBody"),
    },
    {
      id: "verify",
      title: t("places.connect.step.verify"),
      description: t("places.connect.pair.step.verifyBody"),
    },
  ] as const;
}

/**
 * Connecting an Operator registered as a pair (ADR-0124): one setup for
 * its cluster manager and its control service, each issued its own key
 * in the same step, each key saved as its own file and placed in its
 * own Secret, and both seen to sign in. Only an identity holding no
 * live key is issued one, so a setup left between the two resumes by
 * issuing the missing key; rotating either is that identity's own
 * setup page. The private keys live in this component's state alone,
 * from the answers that issued them until the wizard unmounts.
 */
export function PairConnectWizard({
  org,
  name,
  identities,
  problem,
  initialStep,
  canIssue,
  operatorsHref,
}: {
  org: string;
  /** What the Operator is called: its cluster manager's name. */
  name: string;
  identities: Record<Identity, PairIdentity>;
  /** Why an identity or its keys were not read, if they were not. */
  problem: "unreachable" | "forbidden" | null;
  initialStep: Exclude<ConnectStep, "register">;
  /**
   * Whether a policy lets the caller issue a key to an identity holding
   * no live one, which is every key this setup issues.
   */
  canIssue: boolean;
  operatorsHref: string;
}) {
  const t = useTranslator();
  const noun = (role: Identity) => t(`places.connect.${role}`);
  const [issued, setIssued] = useState<Partial<Record<Identity, Issued>>>({});
  const [refusal, setRefusal] = useState<IssueOperatorKeyState | null>(null);
  const [kept, setKept] = useState<Identity[]>([]);
  const [step, setStep] =
    useState<Exclude<ConnectStep, "register">>(initialStep);
  const [pending, startTransition] = useTransition();
  const hydrated = useHydrated();

  const unkeyed = ROLES.filter(
    (role) =>
      issued[role] === undefined &&
      liveKeys(identities[role].keys).length === 0,
  );
  // Each identity's key the page waits on: the one issued in this
  // sitting, or the newest live one garam holds.
  const target = (role: Identity) => {
    const kid =
      issued[role]?.kid ?? liveKeys(identities[role].keys).at(-1)?.kid;
    return identities[role].keys.find((key) => key.kid === kid);
  };
  const signedIn = (role: Identity) => target(role)?.lastExchangedAt;
  const verified = ROLES.every((role) => signedIn(role) !== undefined);
  const revealing = ROLES.find(
    (role) => issued[role] !== undefined && !kept.includes(role),
  );

  useRefreshWhileVisible(step === "verify" && !verified);

  const issueKeys = () =>
    startTransition(async () => {
      setRefusal(null);
      // One write per identity; a refusal stops before the next, and a
      // retry issues only what is still missing.
      for (const role of unkeyed) {
        const form = new FormData();
        form.set("org", org);
        form.set("operator", identities[role].operator);
        form.set("rotation", "planned");
        const answer = await orRefusal(
          issueOperatorKey({ status: "idle" }, form),
        );
        if (answer.status !== "issued") {
          startTransition(() => setRefusal(answer));
          return;
        }
        startTransition(() =>
          setIssued((current) => ({ ...current, [role]: answer })),
        );
      }
    });

  const index = ORDER.indexOf(step);
  const completed = ORDER.filter(
    (id, at) => at < index || (id === "verify" && verified),
  );
  const anyIssued = ROLES.some((role) => issued[role] !== undefined);
  const showSteps = problem === null || anyIssued;

  return (
    <WizardPage
      title={t("places.connect.title", { name })}
      steps={pairSteps(t)}
      current={verified ? "verify" : step}
      completed={completed}
    >
      {problem === "unreachable" && (
        <Banner tone="warn" title={t("shared.apiUnreachableTitle")}>
          {t("shared.apiUnreachableBody", {
            subject: t("places.connect.thisSetup"),
          })}
        </Banner>
      )}
      {problem === "forbidden" && (
        <RefusedRead subject={t("places.connect.thisPair")} />
      )}

      {showSteps && step === "issue" && (
        <div className="flex flex-col gap-5">
          <div className="flex flex-col gap-1.5">
            <h2 className="text-base">{t("places.connect.pair.step.issue")}</h2>
            <p className="text-muted-foreground">
              {t("places.connect.pair.issueBody")}
            </p>
          </div>
          <ul className="flex flex-col gap-2">
            {ROLES.map((role) => (
              <li
                key={role}
                className="flex items-center justify-between gap-3 rounded-lg border px-3 py-2.5"
              >
                <span className="flex min-w-0 flex-col">
                  <span className="font-medium capitalize">{noun(role)}</span>
                  <span className="font-mono text-xs text-muted-foreground">
                    {identities[role].operator}
                  </span>
                </span>
                <span className="text-muted-foreground">
                  {unkeyed.includes(role)
                    ? t("places.connect.pair.noKey")
                    : t("places.connect.pair.hasKey")}
                </span>
              </li>
            ))}
          </ul>
          {refusal?.status === "unconfigured" && (
            <Banner tone="info" title={t("places.connect.unconfigured")}>
              {withSlot(
                t("places.connect.unconfiguredBody", { env: "{env}" }),
                "env",
                <code>GARAM_MACHINE_TOKEN_URL</code>,
              )}
            </Banner>
          )}
          {refusal?.status === "unavailable" && (
            <Banner tone="warn" title={t("places.connect.unavailable")}>
              {t("places.connect.tryAgain")}
            </Banner>
          )}
          {refusal?.status === "error" && <Refusal>{refusal.message}</Refusal>}
          <div>
            {unkeyed.length > 0 && !canIssue ? (
              <Banner tone="info" title={t("places.connect.pair.noPolicy")} />
            ) : unkeyed.length > 0 ? (
              <Button
                type="button"
                disabled={!hydrated || pending}
                onClick={issueKeys}
              >
                <KeyRound />
                {pending
                  ? t("places.connect.issuing")
                  : unkeyed.length === 2
                    ? t("places.connect.pair.issueBoth")
                    : t("places.connect.pair.issueOne", {
                        noun: noun(unkeyed[0]),
                      })}
              </Button>
            ) : (
              <Button type="button" onClick={() => setStep("place")}>
                {t("places.connect.pair.step.place")}
                <ArrowRight />
              </Button>
            )}
          </div>
        </div>
      )}

      {showSteps && step === "place" && (
        <div className="flex flex-col gap-6">
          <div className="flex flex-col gap-1.5">
            <h2 className="text-base">{t("places.connect.pair.step.place")}</h2>
            <p className="text-muted-foreground">
              {t("places.connect.pair.placeBody")}
            </p>
          </div>
          {ROLES.map((role) => {
            const identity = identities[role];
            const answer = issued[role];
            const clientId = answer?.clientId ?? identity.clientId;
            return (
              <section
                key={role}
                aria-label={t("places.connect.pair.keyOf", {
                  noun: noun(role),
                })}
                className="flex flex-col gap-3"
              >
                <h3 className="font-medium capitalize">{noun(role)}</h3>
                {answer === undefined && (
                  <Banner tone="info" title={t("places.connect.shownOnce")}>
                    <Link
                      href={`${operatorsHref}/${identity.operator}/connect?rotate`}
                      className="font-medium underline underline-offset-4"
                    >
                      {t("places.connect.issueReplacement")}
                    </Link>
                  </Banner>
                )}
                {clientId !== undefined && (
                  <CopyField
                    label={t("places.connect.clientId")}
                    value={clientId}
                  />
                )}
                <p className="text-muted-foreground">
                  {placementNote(role, t)}
                </p>
                <CodeBlock
                  label={t("places.connect.copyCommand", { noun: noun(role) })}
                  code={secretSnippet(role, {
                    keyFile: `./${identity.operator}.pem`,
                    clientId:
                      clientId ?? t("places.connect.clientIdPlaceholder"),
                    tokenUrl:
                      answer?.tokenUrl ??
                      t("places.connect.tokenUrlPlaceholder"),
                  })}
                />
              </section>
            );
          })}
          <div>
            <Button onClick={() => setStep("verify")}>
              {t("places.connect.pair.placed")}
              <ArrowRight />
            </Button>
          </div>
        </div>
      )}

      {showSteps && step === "verify" && (
        <div className="flex flex-col gap-5">
          <h2 className="text-base">{t("places.connect.verify")}</h2>
          {verified ? (
            <Banner tone="ok" title={t("places.connect.connected", { name })}>
              {t("places.connect.pair.connected")}
            </Banner>
          ) : null}
          <ul className="flex flex-col gap-2">
            {ROLES.map((role) => {
              const at = signedIn(role);
              return (
                <li
                  key={role}
                  className="flex items-center justify-between gap-3 rounded-lg border px-3 py-2.5"
                >
                  <span className="font-medium capitalize">{noun(role)}</span>
                  {at !== undefined ? (
                    <span>
                      {withSlot(
                        t("places.connect.pair.signedIn", { when: "{when}" }),
                        "when",
                        <Time value={at} />,
                      )}
                    </span>
                  ) : (
                    <span role="status">
                      <StatusDot
                        tone="info"
                        label={t("places.connect.waiting")}
                      />
                    </span>
                  )}
                </li>
              );
            })}
          </ul>
          <div className="flex flex-wrap gap-2">
            <Button asChild variant="outline">
              <Link
                href={`${operatorsHref}/${identities.manager.operator}?tab=keys`}
              >
                {t("places.connect.goTo", { name })}
                <ArrowRight />
              </Link>
            </Button>
            {!verified && (
              <Button variant="ghost" onClick={() => setStep("place")}>
                {t("places.connect.pair.backToPlace")}
              </Button>
            )}
          </div>
        </div>
      )}

      {revealing !== undefined && (
        <SecretReveal
          open
          title={t("places.connect.pair.saveKey", { noun: noun(revealing) })}
          description={t("places.connect.shownNow")}
          secret={issued[revealing]?.privateKeyPem ?? ""}
          noun={t("places.connect.privateKey")}
          filename={`${identities[revealing].operator}.pem`}
          onDone={() => {
            const next = [...kept, revealing];
            setKept(next);
            if (
              ROLES.every(
                (role) => issued[role] === undefined || next.includes(role),
              ) &&
              unkeyed.length === 0
            )
              setStep("place");
          }}
        />
      )}
    </WizardPage>
  );
}
