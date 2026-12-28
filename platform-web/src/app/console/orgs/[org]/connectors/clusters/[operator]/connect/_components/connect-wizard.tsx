"use client";

import { ArrowRight, Check, Copy, KeyRound, Plus } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState, useTransition } from "react";

import { Banner } from "@garam/design/components/banner";
import { CopyField } from "@/components/copy-field";
import { Refusal } from "@garam/design/components/refusal";
import { SecretReveal } from "@/components/secret-reveal";
import { StatusDot } from "@/components/status-dot";
import { Time } from "@/components/time";
import { Button } from "@garam/design/ui/button";
import { TabsContent, TabsList } from "@garam/design/ui/tabs";
import { AddressTab, AddressTabs } from "@/components/address-tabs";
import {
  issueOperatorKey,
  type IssueOperatorKeyState,
} from "@/features/orgs/actions";
import type { OperatorKey } from "@/features/orgs";
import { useCopy } from "@garam/design/hooks/use-copy";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { withSlot, withSlots } from "@/lib/messages/slot";
import type { Translate } from "@/lib/messages";
import { orRefusal } from "@/lib/unsent-action";

import { ActionDialog } from "../../../../../../../_components/action-dialog";
import { RefusedRead } from "../../../../../../../_components/refused-read";
import { WizardPage } from "../../../../../../../_components/templates/wizard-page";
import { MAX_LIVE_KEYS, liveKeys } from "../../../_components/operator-status";
import { secretSnippet, type Identity } from "./secret-snippet";

/** The wizard's steps, in order. */
export type ConnectStep = "register" | "issue" | "place" | "verify";

/** The wizard's steps for one identity, worded for the reader. */
export function connectSteps(t: Translate) {
  return [
    {
      id: "register",
      title: t("places.connect.step.register"),
      description: t("places.connect.step.registerBody"),
    },
    {
      id: "issue",
      title: t("places.connect.step.issue"),
      description: t("places.connect.step.issueBody"),
    },
    {
      id: "place",
      title: t("places.connect.step.place"),
      description: t("places.connect.step.placeBody"),
    },
    {
      id: "verify",
      title: t("places.connect.step.verify"),
      description: t("places.connect.step.verifyBody"),
    },
  ] as const;
}

export const ORDER: readonly ConnectStep[] = [
  "register",
  "issue",
  "place",
  "verify",
];

/** How often the verify step asks again while it is on screen. */
const POLL_MS = 5_000;

const initialState: IssueOperatorKeyState = { status: "idle" };

/**
 * Re-reads the page every `POLL_MS` while `active` and the tab is
 * visible, so a key's first sign-in reaches the verify step without a
 * reload. It stops when the step leaves or the tab is hidden.
 */
export function useRefreshWhileVisible(active: boolean) {
  const router = useRouter();
  useEffect(() => {
    if (!active) return;
    let timer: ReturnType<typeof setInterval> | undefined;
    const start = () => {
      if (timer === undefined)
        timer = setInterval(() => router.refresh(), POLL_MS);
    };
    const stop = () => {
      if (timer !== undefined) clearInterval(timer);
      timer = undefined;
    };
    const onVisibility = () =>
      document.visibilityState === "visible" ? start() : stop();
    onVisibility();
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      stop();
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [active, router]);
}

/** A command to copy, in mono, with its copy control. */
export function CodeBlock({ label, code }: { label: string; code: string }) {
  const t = useTranslator();
  const { outcome, copy } = useCopy(code);
  return (
    <div className="relative">
      <pre
        tabIndex={0}
        className="overflow-x-auto rounded-lg border bg-muted px-3 py-2.5 pr-11 font-mono text-xs leading-relaxed"
      >
        {code}
      </pre>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={t("shared.copyLabel", { label })}
        onClick={copy}
        className="absolute top-1.5 right-1.5"
      >
        {outcome === "copied" ? <Check className="text-ok" /> : <Copy />}
      </Button>
    </div>
  );
}

/**
 * Connecting one registered identity of an Operator (ADR-0102): register
 * it, issue its key, place the key in the Operator's Secret, and see its
 * first sign-in. The step it opens on comes from what garam holds, so a
 * person who leaves resumes where they were; the private key alone lives
 * in this component's state, from the answer that issued it until the
 * wizard unmounts, and nowhere else. A read that fails is shown here
 * rather than in the wizard's place for the same reason: the render
 * that follows issuing could otherwise unmount that one copy.
 */
export function ConnectWizard({
  org,
  operator,
  name,
  clientId,
  keys,
  problem,
  initialStep,
  canReplace,
  isControlService = false,
  operatorHref,
  operatorsHref,
}: {
  org: string;
  operator: string;
  name: string;
  /**
   * The operator's client_id, which its assertions name and its Secret
   * holds; absent where the operator was not read.
   */
  clientId: string | undefined;
  keys: OperatorKey[];
  /** Why the operator or its keys were not read, if they were not. */
  problem: "unreachable" | "forbidden" | null;
  initialStep: Exclude<ConnectStep, "register">;
  /** garam lets the caller issue a replacement (`iam:operator.reissue`). */
  canReplace: boolean;
  /**
   * The identity is a control service, whose record names its manager
   * (ADR-0124), so there is no second identity left to connect.
   */
  isControlService?: boolean;
  operatorHref: string;
  operatorsHref: string;
}) {
  const t = useTranslator();
  const [state, setState] = useState<IssueOperatorKeyState>(initialState);
  const [pending, startTransition] = useTransition();
  const formAction = (formData: FormData) =>
    startTransition(async () => {
      const next = await orRefusal(issueOperatorKey(state, formData));
      // State set after an await is its own transition (React 19).
      startTransition(() => setState(next));
    });
  const hydrated = useHydrated();
  const [step, setStep] =
    useState<Exclude<ConnectStep, "register">>(initialStep);
  const [kept, setKept] = useState<string | null>(null);
  const [chosenRotation, setRotation] = useState<"planned" | "immediate">(
    "planned",
  );

  const issued = state.status === "issued" ? state : null;
  const live = liveKeys(keys);
  // At the limit only replacing is a transition garam accepts, so it is
  // the one offered.
  const atLimit = live.length >= MAX_LIVE_KEYS;
  const rotation = atLimit ? "immediate" : chosenRotation;
  const latest = live.at(-1);
  const target = issued?.kid ?? latest?.kid;
  const targetKey = keys.find((key) => key.kid === target);
  const verifiedAt = step === "verify" ? targetKey?.lastExchangedAt : undefined;
  const verified = verifiedAt !== undefined;
  // A key revoked before its first sign-in never signs in, so the step
  // stops asking rather than waiting on it.
  const withdrawn = targetKey?.state === "revoked";

  useRefreshWhileVisible(step === "verify" && !verified && !withdrawn);

  const index = ORDER.indexOf(step);
  const completed = ORDER.filter(
    (id, at) => at < index || (id === "verify" && verified),
  );
  const keyFile = `./${operator}.pem`;
  const placeClientId = issued?.clientId ?? clientId;
  // A failed read leaves nothing to act on, unless a key was issued in
  // this sitting: it is still placed from what issuing answered.
  const showSteps = problem === null || issued !== null;

  return (
    <WizardPage
      title={t("places.connect.title", { name })}
      steps={connectSteps(t)}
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
        <RefusedRead subject={t("places.connect.thisIdentity")} />
      )}

      {showSteps && step === "issue" && (
        <div className="flex flex-col gap-5">
          <h2 className="text-base">{t("places.connect.step.issue")}</h2>
          {state.status === "unconfigured" && (
            <Banner tone="info" title={t("places.connect.unconfigured")}>
              {withSlot(
                t("places.connect.unconfiguredBody", { env: "{env}" }),
                "env",
                <code>GARAM_MACHINE_TOKEN_URL</code>,
              )}
            </Banner>
          )}
          {state.status === "unavailable" && (
            <Banner tone="warn" title={t("places.connect.unavailable")}>
              {t("places.connect.tryAgain")}
            </Banner>
          )}
          <form action={formAction} className="flex flex-col gap-5">
            <input type="hidden" name="org" value={org} />
            <input type="hidden" name="operator" value={operator} />
            {live.length > 0 ? (
              <fieldset className="flex flex-col gap-2">
                <legend className="mb-1 font-medium">
                  {t("places.connect.holdsKey")}
                </legend>
                <label className="flex items-start gap-2.5 rounded-lg border px-3 py-2.5 has-checked:border-primary has-disabled:opacity-60">
                  <input
                    type="radio"
                    name="rotation"
                    value="planned"
                    checked={rotation === "planned"}
                    disabled={atLimit}
                    aria-describedby={atLimit ? "rotation-limit" : undefined}
                    onChange={() => setRotation("planned")}
                    className="mt-0.5 size-4 accent-primary"
                  />
                  <span className="flex flex-col gap-0.5">
                    <span className="font-medium">
                      {t("places.connect.rotate")}
                    </span>
                    <span className="text-muted-foreground">
                      {t("places.connect.rotateBody")}
                    </span>
                    {atLimit && (
                      <span id="rotation-limit" className="text-foreground">
                        {t("places.connect.atLimit")}
                      </span>
                    )}
                  </span>
                </label>
                <label className="flex items-start gap-2.5 rounded-lg border px-3 py-2.5 has-checked:border-primary">
                  <input
                    type="radio"
                    name="rotation"
                    value="immediate"
                    checked={rotation === "immediate"}
                    onChange={() => setRotation("immediate")}
                    className="mt-0.5 size-4 accent-primary"
                  />
                  <span className="flex flex-col gap-0.5">
                    <span className="font-medium">
                      {t("places.connect.replaceNow")}
                    </span>
                    <span className="text-muted-foreground">
                      {t("places.connect.replaceNowBody")}
                    </span>
                  </span>
                </label>
              </fieldset>
            ) : (
              <input type="hidden" name="rotation" value="planned" />
            )}
            {state.status === "error" && <Refusal>{state.message}</Refusal>}
            <div>
              {live.length > 0 && rotation === "immediate" ? (
                <ActionDialog
                  trigger={
                    <Button
                      type="button"
                      variant="destructive"
                      disabled={!hydrated || pending}
                    >
                      {t("places.connect.replaceKeyNow")}
                    </Button>
                  }
                  title={t("places.connect.replaceTitle", { name })}
                  description={<p>{t("places.connect.replaceBody")}</p>}
                  action={issueOperatorKey}
                  initialState={initialState}
                  fields={{ org, operator, rotation: "immediate" }}
                  confirmLabel={t("places.connect.replaceKeyNow")}
                  pendingLabel={t("places.connect.replacing")}
                  destructive
                  done={(answer) => answer.status !== "error"}
                  // A refusal is said in the dialog; any other answer
                  // is the wizard's.
                  onAnswer={(answer) =>
                    answer.status !== "error" && setState(answer)
                  }
                />
              ) : (
                <Button type="submit" disabled={!hydrated || pending}>
                  <KeyRound />
                  {pending
                    ? t("places.connect.issuing")
                    : live.length > 0
                      ? t("places.connect.issueNew")
                      : t("places.connect.issueKey")}
                </Button>
              )}
            </div>
          </form>
        </div>
      )}

      {showSteps && step === "place" && placeClientId !== undefined && (
        <PlaceStep
          keyFile={keyFile}
          clientId={placeClientId}
          tokenUrl={issued?.tokenUrl}
          resumed={issued === null}
          replaceHref={canReplace ? "?rotate" : undefined}
          onPlaced={() => setStep("verify")}
        />
      )}

      {showSteps && step === "verify" && (
        <div className="flex flex-col gap-5">
          <h2 className="text-base">{t("places.connect.verify")}</h2>
          {verifiedAt !== undefined ? (
            <Banner tone="ok" title={t("places.connect.connected", { name })}>
              {withSlot(
                t("places.connect.signedIn", { when: "{when}" }),
                "when",
                <Time value={verifiedAt} />,
              )}
            </Banner>
          ) : withdrawn ? (
            <Banner tone="warn" title={t("places.connect.revoked")}>
              {t("places.connect.revokedBody")}
            </Banner>
          ) : (
            <div role="status" className="flex items-center gap-2">
              <StatusDot tone="info" label={t("places.connect.waiting")} />
            </div>
          )}
          <div className="flex flex-wrap gap-2">
            {verified && !isControlService && (
              <Button asChild>
                <Link href={`${operatorsHref}?connect=${operator}`}>
                  <Plus />
                  {t("places.connect.connectControl")}
                </Link>
              </Button>
            )}
            <Button asChild variant="outline">
              <Link href={`${operatorHref}?tab=keys`}>
                {t("places.connect.goTo", { name })}
                <ArrowRight />
              </Link>
            </Button>
            {withdrawn && canReplace && (
              <Button asChild variant="ghost">
                <Link href="?rotate">{t("places.connect.issueNewKey")}</Link>
              </Button>
            )}
            {!verified && !withdrawn && (
              <Button variant="ghost" onClick={() => setStep("place")}>
                {t("places.connect.backToPlace")}
              </Button>
            )}
          </div>
        </div>
      )}

      {issued && (
        <SecretReveal
          open={kept !== issued.kid}
          title={t("places.connect.saveKey")}
          description={t("places.connect.shownNow")}
          secret={issued.privateKeyPem}
          noun={t("places.connect.privateKey")}
          filename={`${operator}.pem`}
          onDone={() => {
            setKept(issued.kid);
            setStep("place");
          }}
        />
      )}
    </WizardPage>
  );
}

const Code = ({ children }: { children: string }) => (
  <code className="font-mono text-xs">{children}</code>
);

/** Where each identity mounts its Secret, under the snippet. */
export function placementNote(identity: Identity, t: Translate) {
  return identity === "manager"
    ? withSlots(t("places.connect.noteManager", { path: "{path}" }), {
        path: <Code>/etc/garam/credential</Code>,
      })
    : withSlots(
        t("places.connect.noteControl", {
          key: "{key}",
          id: "{id}",
          url: "{url}",
        }),
        {
          key: <Code>--operator-private-key-file</Code>,
          id: <Code>--operator-client-id-file</Code>,
          url: <Code>--operator-token-url-file</Code>,
        },
      );
}

/**
 * Where the key goes: the Secret each identity mounts read-only, from
 * garam-agent-operator `c730884` (ADR 0072). The private key goes in as
 * the file it was saved to; the client ID and token URL beside it.
 */
const IDENTITIES = ["manager", "control"] as const;

function PlaceStep({
  keyFile,
  clientId,
  tokenUrl,
  resumed,
  replaceHref,
  onPlaced,
}: {
  keyFile: string;
  clientId: string;
  tokenUrl: string | undefined;
  /** The key was issued earlier, so its private half is not at hand. */
  resumed: boolean;
  /** Where a replacement is issued; absent where garam denies it. */
  replaceHref: string | undefined;
  onPlaced: () => void;
}) {
  const t = useTranslator();
  const shownTokenUrl = tokenUrl ?? t("places.connect.tokenUrlPlaceholder");

  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-col gap-1.5">
        <h2 className="text-base">{t("places.connect.step.place")}</h2>
        <p className="text-muted-foreground">{t("places.connect.placeBody")}</p>
      </div>
      {resumed && (
        <Banner tone="info" title={t("places.connect.shownOnce")}>
          {replaceHref !== undefined && (
            <Link
              href={replaceHref}
              className="font-medium underline underline-offset-4"
            >
              {t("places.connect.issueReplacement")}
            </Link>
          )}
        </Banner>
      )}
      <div className="grid gap-4 sm:grid-cols-2">
        <CopyField label={t("places.connect.clientId")} value={clientId} />
        {tokenUrl ? (
          <CopyField label={t("places.connect.tokenUrl")} value={tokenUrl} />
        ) : (
          <div className="flex flex-col gap-1">
            <span className="text-muted-foreground">
              {t("places.connect.tokenUrl")}
            </span>
            <span>{t("places.connect.tokenUrlLater")}</span>
          </div>
        )}
      </div>
      <AddressTabs values={IDENTITIES} className="gap-4">
        <TabsList variant="line" className="w-full justify-start border-b">
          <AddressTab value="manager" className="flex-none px-2">
            {t("places.connect.managerTab")}
          </AddressTab>
          <AddressTab value="control" className="flex-none px-2">
            {t("places.connect.controlTab")}
          </AddressTab>
        </TabsList>
        {IDENTITIES.map((identity) => (
          <TabsContent
            key={identity}
            value={identity}
            className="flex flex-col gap-3"
          >
            <p className="text-muted-foreground">
              {placementNote(identity, t)}
            </p>
            <CodeBlock
              label={t("places.connect.copyCommand", {
                noun: t(`places.connect.${identity}`),
              })}
              code={secretSnippet(identity, {
                keyFile,
                clientId,
                tokenUrl: shownTokenUrl,
              })}
            />
          </TabsContent>
        ))}
      </AddressTabs>
      <div>
        <Button onClick={onPlaced}>
          {t("places.connect.placed")}
          <ArrowRight />
        </Button>
      </div>
    </div>
  );
}
