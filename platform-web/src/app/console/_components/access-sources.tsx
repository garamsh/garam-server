"use client";

import Link from "next/link";

import { Badge } from "@garam/design/ui/badge";
import type { AccessEntry, RefusableRead } from "@/features/orgs";
import { parseGrn, slugFromGrn } from "@/lib/grn";
import { useTranslator } from "@/lib/messages/locale-context";

import { orgHref } from "./navigation";
import { roleLabel } from "./role-label";
import { Section } from "./section";

/** The kind of resource a role is held on, read off its GRN. */
function resourceKind(grn: string): "organization" | "project" | "group" {
  const type = parseGrn(grn)?.serviceType;
  return type === "project"
    ? "project"
    : type === "group"
      ? "group"
      : "organization";
}

/**
 * Where each role a person or a bot holds comes from (ADR-0363): the
 * membership itself, a group they are in, or a project they are in,
 * each a row with the role, the resource and the source, and a link
 * to the group or project the role comes through. A bot's role from a
 * group its owner is not in is shown held back, with the reason, since
 * a bot holds no more than its owner. The highest role on a resource
 * is the one that counts, and a guardrail can still forbid what a role
 * permits, which the card says first.
 */
export function AccessSources({
  org,
  read,
}: {
  org: string;
  read: RefusableRead<AccessEntry[]>;
}) {
  const t = useTranslator();
  return (
    <Section
      title={t("people.access.title")}
      description={t("people.access.note")}
    >
      {read.status === "unreachable" ? (
        <p className="text-muted-foreground">
          {t("people.access.unreachable")}
        </p>
      ) : read.status === "forbidden" ? (
        <p className="text-muted-foreground">{t("people.access.refused")}</p>
      ) : read.data.length === 0 ? (
        <p className="text-muted-foreground">{t("people.access.empty")}</p>
      ) : (
        <ul className="flex flex-col divide-y rounded-xl border">
          {read.data.map((entry) => {
            const held = entry.standing === "held";
            const standing = entry.standing;
            const via =
              entry.source.kind === "group"
                ? {
                    href: `${orgHref(org, "teams")}/${slugFromGrn(entry.source.grn)}`,
                    label: t("people.access.open.group"),
                  }
                : entry.source.kind === "project"
                  ? {
                      href: `${orgHref(org, "projects")}/${slugFromGrn(entry.source.grn)}`,
                      label: t("people.access.open.project"),
                    }
                  : null;
            return (
              <li
                key={`${entry.resourceGrn} ${entry.source.grn} ${entry.role}`}
                className="flex flex-wrap items-center justify-between gap-3 px-4 py-3"
              >
                <div className="flex min-w-0 flex-col gap-0.5">
                  <span>
                    <Badge variant={held ? "secondary" : "outline"}>
                      {roleLabel(t, entry.role)}
                    </Badge>{" "}
                    <span className="font-medium">{entry.resourceName}</span>{" "}
                    <span className="text-muted-foreground">
                      (
                      {t(
                        `people.access.kind.${resourceKind(entry.resourceGrn)}`,
                      )}
                      )
                    </span>
                  </span>
                  <span className="text-muted-foreground text-xs">
                    {entry.source.kind === "membership"
                      ? t("people.access.direct")
                      : t(`people.access.from.${entry.source.kind}`, {
                          name: entry.source.name,
                        })}
                    {standing !== "held" &&
                      ` · ${t(`people.access.${standing}`)}`}
                  </span>
                </div>
                {via !== null && (
                  <Link
                    href={via.href}
                    className="text-sm underline-offset-4 hover:underline"
                  >
                    {via.label}
                  </Link>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </Section>
  );
}
