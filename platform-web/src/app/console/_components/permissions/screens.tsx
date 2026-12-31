"use client";

import {
  unstable_rethrow,
  usePathname,
  useRouter,
  useSearchParams,
} from "next/navigation";
import { useCallback, useMemo, useState } from "react";

import { Rows } from "@garam/design/components/rows-loading";
import { RuleEditor } from "@garam/design/permissions/editor.tsx";
import { PermissionsProvider } from "@garam/design/permissions/env.tsx";
import type { Tab } from "@garam/design/permissions/head.tsx";
import { RuleList } from "@garam/design/permissions/list.tsx";
import type { RuleDraft } from "@garam/design/permissions/editor.tsx";
import type { Effect } from "@garam/design/permissions/port.ts";
import {
  RULE_TABS,
  RuleView,
  type RuleTab,
} from "@garam/design/permissions/rule.tsx";
import { TryRules } from "@garam/design/permissions/try-rules.tsx";
import { useRead } from "@garam/design/skills/env.tsx";
import type { TrialQuestion } from "@garam/design/permissions/trial.tsx";

import { useAddressChoice } from "@/hooks/use-address";
import { useTranslator } from "@/lib/messages/locale-context";
import { unaskedIn } from "@/lib/policy-text";

import { setCrumbLeaf } from "../frame/crumbs";
import { NEW_ITEM, orgHref } from "../navigation";
import { permissionsPort, ruleWrites, usePermissionsEnv } from "./port";

function useAddresses(org: string) {
  const router = useRouter();
  return useMemo(() => {
    const base = orgHref(org, "permissions");
    const rule = (id: string) => `${base}/${encodeURIComponent(id)}`;
    return {
      list: () => router.push(base),
      rule: (id: string) => router.push(rule(id)),
      create: () => router.push(`${base}/${NEW_ITEM}`),
      edit: (id: string) => router.push(`${rule(id)}/new-version`),
      test: (id?: string) =>
        router.push(
          id ? `${base}/try?rule=${encodeURIComponent(id)}` : `${base}/try`,
        ),
      tab: (tab: Tab) => router.push(tab === "try" ? `${base}/try` : base),
    };
  }, [router, org]);
}

function Frame({ children }: { children: React.ReactNode }) {
  const env = usePermissionsEnv();
  return (
    <PermissionsProvider env={env}>
      {/* The tables take the page's whole width. */}
      <div data-wide className="contents">
        {children}
      </div>
    </PermissionsProvider>
  );
}

// Says which actions a rule names that no operation asks yet.
function Unasked({ actions }: { actions: readonly string[] }) {
  const translate = useTranslator();
  const { label } = usePermissionsEnv();
  // The region stands before it has words, so a reader is told of them.
  return (
    <p role="status" className="text-sm text-warn empty:hidden">
      {actions.length > 0 &&
        translate("permissions.unasked", {
          actions: actions.map((id) => label("action", id)).join(", "),
        })}
    </p>
  );
}

// The editor's check, and what the text last found sound names that
// nothing asks: what is typed as code leaves the editor by its checks
// alone.
function useChecked(org: string, asked: readonly string[] | undefined) {
  const [sound, setSound] = useState("");
  const check = useMemo(() => {
    const ask = ruleWrites.check(org);
    return async (...[kind, draft]: Parameters<typeof ask>) => {
      const answer = await ask(kind, draft);
      if (answer.status === "ok") {
        const text = "text" in draft ? String(draft.text) : answer.text;
        setSound(answer.problems.length === 0 ? (text ?? "") : "");
      }
      return answer;
    };
  }, [org]);
  return { check, unasked: unaskedIn(sound, asked ?? []) };
}

export function ConsoleRules({ org }: { org: string }) {
  const to = useAddresses(org);
  return (
    <Frame>
      {/* Where the console dresses the head and the list (console.css). */}
      <div data-console-rules="" className="contents">
        <RuleList
          port={permissionsPort}
          org={org}
          onTab={to.tab}
          show={(rule) => to.rule(rule)}
          create={to.create}
        />
      </div>
    </Frame>
  );
}

// The rule's open tab is in the address (`?tab=`), as every detail's is.
function useRuleTabs() {
  const [shown, show] = useAddressChoice("tab", RULE_TABS, "permissions");
  const path = usePathname();
  const query = useSearchParams();
  const href = (tab: RuleTab) => {
    const next = new URLSearchParams(query?.toString());
    if (tab === "permissions") next.delete("tab");
    else next.set("tab", tab);
    return next.size ? `${path}?${next}` : (path ?? "");
  };
  return { shown, href, show };
}

export function ConsoleRule({ org, rule }: { org: string; rule: string }) {
  const to = useAddresses(org);
  const tabs = useRuleTabs();
  const [unasked, setUnasked] = useState<string[]>([]);
  const port = useMemo(
    () => ({
      ...permissionsPort,
      rule: async (...of: Parameters<typeof permissionsPort.rule>) => {
        const detail = await permissionsPort.rule(...of);
        setCrumbLeaf(
          `${orgHref(of[0], "permissions")}/${encodeURIComponent(of[1])}`,
          detail.rule.name,
        );
        const body = detail.versions.find(
          (one) => one.version === detail.current,
        )?.body;
        setUnasked(
          body?.kind === "text"
            ? unaskedIn(body.text, detail.names.actions)
            : [],
        );
        return detail;
      },
    }),
    [],
  );
  return (
    <Frame>
      <Unasked actions={unasked} />
      {/* Where the console dresses the rule (console.css). */}
      <div data-console-rule="" className="contents">
        <RuleView
          port={port}
          org={org}
          rule={rule}
          back={to.list}
          edit={() => to.edit(rule)}
          test={() => to.test(rule)}
          tabs={tabs}
        />
      </div>
    </Frame>
  );
}

export function ConsoleTrial({ org, rule }: { org: string; rule?: string }) {
  const to = useAddresses(org);
  return (
    <Frame>
      {/* Where the console dresses the head and the list (console.css). */}
      <div data-console-rules="" className="contents">
        <TryRules
          port={permissionsPort}
          org={org}
          rule={rule}
          onTab={to.tab}
          create={to.create}
          open={(found) => to.rule(found)}
        />
      </div>
    </Frame>
  );
}

// What a save waits on and was refused with.
function useSaving(save: (draft: RuleDraft) => Promise<void>) {
  const env = usePermissionsEnv();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  return {
    saving,
    error,
    onSave: async (draft: RuleDraft) => {
      setSaving(true);
      setError(undefined);
      try {
        await save(draft);
      } catch (refused) {
        unstable_rethrow(refused);
        setError(env.why(refused));
        setSaving(false);
      }
    },
  };
}

function useAsk(org: string, rule?: string) {
  return useCallback(
    (effect: Effect, text: string, question: TrialQuestion) =>
      permissionsPort.ask(org, { rule, effect, text }, question),
    [org, rule],
  );
}

function Unread({ failure }: { failure: unknown }) {
  const env = usePermissionsEnv();
  return failure === undefined ? (
    <Rows label={env.t("rules.title")} />
  ) : (
    <p role="alert" className="text-sm text-danger">
      {env.t("rules.failed", { reason: env.why(failure) })}
    </p>
  );
}

function NewRule({
  org,
  mayAllow,
  mayBlock,
}: {
  org: string;
  mayAllow: boolean;
  mayBlock: boolean;
}) {
  const to = useAddresses(org);
  const load = useCallback(() => permissionsPort.names(org), [org]);
  const names = useRead(load, undefined, { org, screen: "permissions" });
  const { check, unasked } = useChecked(org, names.data?.actions);
  const ask = useAsk(org);
  const saving = useSaving(async (draft) => {
    const { id } = await ruleWrites.create(org, draft);
    to.rule(id);
  });
  return names.data ? (
    <>
      <RuleEditor
        names={names.data}
        check={check}
        ask={ask}
        mayAllow={mayAllow}
        mayBlock={mayBlock}
        onCancel={to.list}
        {...saving}
      />
      <Unasked actions={unasked} />
    </>
  ) : (
    <Unread failure={names.failure} />
  );
}

export function ConsoleNewRule(props: React.ComponentProps<typeof NewRule>) {
  return (
    <Frame>
      <NewRule {...props} />
    </Frame>
  );
}

function EditRule({ org, rule }: { org: string; rule: string }) {
  const to = useAddresses(org);
  const load = useCallback(() => permissionsPort.rule(org, rule), [org, rule]);
  // Not held: the editor starts with the text it is given, and a save
  // over a text read earlier would undo a version saved since.
  const read = useRead(load);
  const { check, unasked } = useChecked(org, read.data?.names.actions);
  const ask = useAsk(org, rule);
  const saving = useSaving(async (draft) => {
    const detail = read.data;
    const body = detail?.versions.find(
      (one) => one.version === detail.current,
    )?.body;
    if (!detail || body?.kind !== "text") return;
    await ruleWrites.edit(
      org,
      rule,
      { name: detail.rule.name, text: body.text },
      draft,
    );
    to.rule(rule);
  });
  const translate = useTranslator();
  const detail = read.data;
  if (!detail) return <Unread failure={read.failure} />;
  const current = detail.versions.find(
    (one) => one.version === detail.current,
  )?.body;
  // A role is changed where it was given.
  if (!detail.mayWrite || current?.kind !== "text") {
    return <p>{translate("permissions.why.notEditable")}</p>;
  }
  return (
    <>
      <RuleEditor
        names={detail.names}
        check={check}
        ask={ask}
        renamable
        rule={{
          name: detail.rule.name,
          effect: detail.rule.effect,
          text: current.text,
        }}
        next={Math.max(...detail.versions.map((one) => one.version)) + 1}
        onCancel={() => to.rule(rule)}
        {...saving}
      />
      <Unasked actions={unasked} />
    </>
  );
}

export function ConsoleEditRule(props: { org: string; rule: string }) {
  return (
    <Frame>
      <EditRule {...props} />
    </Frame>
  );
}
