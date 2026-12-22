"use client";

import {
  ControlNotice,
  NO_FIX,
  controlBlocker,
} from "@/components/control-notice";
import { CopyId } from "@/components/copy-id";
import { DescriptionList } from "@/components/description-list";
import { Time } from "@/components/time";
import type { HostedOperator } from "@/features/orgs";
import { useTranslator } from "@/lib/messages/locale-context";
import { withSlot } from "@/lib/messages/slot";
import { controlFailureCopy } from "@/lib/control-refusal-copy";
import { ExecutionParser, segment } from "@/lib/operation-authority";

import { orgHref } from "../../../../_components/navigation";
import { useControlRead } from "./use-control-read";

/**
 * An agent's execution as its hosted operator's control service holds
 * it (#1170): the revision asked for and whether it is still pending,
 * the revision its controller rendered, and what the running agent
 * reported. Effective configuration is only ever the runtime's report;
 * the panel never infers it from the other two. Reading it needs
 * `iam:bot.execution-read`, which reading the agent does not grant.
 */
export function ExecutionPanel({
  org,
  agentGrn,
  hosted,
}: {
  org: string;
  agentGrn: string;
  hosted: HostedOperator | null;
}) {
  const t = useTranslator();
  const blocker = controlBlocker(t, hosted, "iam:bot.execution-read");
  const execution = useControlRead(
    org,
    "iam:bot.execution-read",
    hosted !== null && blocker === null
      ? {
          endpoint: hosted.endpoint,
          audience: hosted.grn,
          path: `/v1/orgs/${segment(org)}/agents/${segment(agentGrn)}/execution`,
          target: agentGrn,
        }
      : null,
    ExecutionParser,
  );

  if (blocker !== null)
    return (
      <ControlNotice
        operatorsHref={orgHref(org, "connectors/clusters")}
        {...blocker}
      />
    );
  if (execution === null || execution.status === "loading") {
    return (
      <p role="status" className="text-muted-foreground">
        Loading…
      </p>
    );
  }
  if (execution.status !== "ok") {
    return (
      <ControlNotice
        operatorsHref={orgHref(org, "connectors/clusters")}
        reason={controlFailureCopy(execution, "iam:bot.execution-read", t)}
        fix={NO_FIX}
      />
    );
  }
  const { desired, rendered, effective } = execution.data;
  return (
    <DescriptionList
      items={[
        {
          term: t("agentPage.exec.desired"),
          description: t(
            desired.pending
              ? "agentPage.exec.revisionPending"
              : "agentPage.exec.revision",
            { revision: desired.revision },
          ),
        },
        {
          term: t("agentPage.exec.rendered"),
          description:
            rendered === null
              ? t("agentPage.exec.notRendered")
              : t("agentPage.exec.revision", { revision: rendered.revision }),
        },
        {
          term: t("agentPage.exec.effective"),
          description:
            effective === null
              ? t("agentPage.exec.noReport")
              : withSlot(
                  t("agentPage.exec.reported", {
                    revision: effective.revision,
                    when: "{when}",
                  }),
                  "when",
                  <Time value={effective.observedAt} />,
                ),
        },
        // The generation is an identifier, so it is offered to copy
        // under a term of its own rather than read inside a sentence.
        ...(effective === null
          ? []
          : [
              {
                term: t("agentPage.exec.generation"),
                description: (
                  <CopyId
                    value={effective.generation}
                    label={t("agentPage.exec.generationLabel")}
                  />
                ),
              },
            ]),
      ]}
    />
  );
}
