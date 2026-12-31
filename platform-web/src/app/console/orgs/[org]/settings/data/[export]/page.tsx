import { notFound } from "next/navigation";

import {
  getOrg,
  lookupOrgExportPassed,
  type OrgExportPassed,
} from "@/features/orgs";
import { companyDataHref } from "@/lib/company-data-address";
import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { parseGrn } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { translator, type Translate } from "@/lib/messages";

import { ApiUnreachable } from "../../../../../_components/api-unreachable";
import {
  conversationHref,
  coworkHref,
} from "../../../../../_components/cowork/links";
import { IntentLink } from "../../../../../_components/intent-link";
import {
  SettingsEmpty,
  SettingsList,
  SettingsPage,
  SettingsRow,
} from "../../../../../_components/settings/frame";
import { SettingsScreen } from "../../../../../_components/settings/screen";

/** Head metadata for the route; Next.js reads it by name. */
export const metadata = CONSOLE_METADATA;

type Props = {
  params: Promise<{ org: string; export: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

const LINK = "underline underline-offset-4";

/** What each kind is called; one added later is a thing of another kind. */
function kindWord(t: Translate, kind: OrgExportPassed["kind"]): string {
  switch (kind) {
    case "document":
    case "comment":
    case "file":
    case "task":
    case "email":
      return t(`settings.data.kind.${kind}`);
    default:
      return t("settings.data.kind.other");
  }
}

/**
 * The console's screen of what a link names, or undefined where it has
 * none: a task has no screen here yet.
 */
function screenOf(org: string, link: string | undefined): string | undefined {
  const at = link === undefined ? null : parseGrn(link);
  if (at?.serviceType !== "document") return undefined;
  const comment = /^comment=(.+)$/.exec(at.locator ?? "")?.[1];
  return comment === undefined
    ? coworkHref(org, at.identifier)
    : conversationHref({ org, page: at.identifier }, comment);
}

/**
 * What could not be put in one file of the organization's data (garam
 * ADR-0484 decision 5): the kind of each, its title where the owner may
 * read it, and what opens it.
 */
export default async function LeftOutPage({ params, searchParams }: Props) {
  const { org, export: id } = await params;
  const { after } = await searchParams;
  const [, read, locale] = await Promise.all([
    getOrg(org),
    lookupOrgExportPassed(
      org,
      id,
      typeof after === "string" ? after : undefined,
    ),
    readLocale(),
  ]);
  if (read.status === "forbidden") notFound();
  const t = translator(locale);
  const next = read.status === "ok" ? read.data.nextPageToken : undefined;
  return (
    <SettingsScreen>
      <SettingsPage title={t("settings.data.leftOut")}>
        <IntentLink
          href={companyDataHref(org)}
          className={`self-start text-sm ${LINK}`}
        >
          {t("settings.data.title")}
        </IntentLink>
        {read.status !== "ok" ? (
          <ApiUnreachable subject={t("settings.data.leftOut")} />
        ) : read.data.passed.length === 0 ? (
          <SettingsEmpty>{t("settings.data.allIn")}</SettingsEmpty>
        ) : (
          <SettingsList label={t("settings.data.leftOut")}>
            {read.data.passed.map((one) => {
              const kind = kindWord(t, one.kind);
              const href = screenOf(org, one.link);
              const name = one.title || t("settings.data.untitled");
              return (
                <li key={`${one.kind} ${one.id}`}>
                  <SettingsRow
                    title={
                      href === undefined ? (
                        name
                      ) : (
                        <IntentLink href={href} className={LINK}>
                          {name}
                        </IntentLink>
                      )
                    }
                    detail={kind}
                  />
                </li>
              );
            })}
          </SettingsList>
        )}
        {next && (
          <IntentLink
            href={`${companyDataHref(org, id)}?${new URLSearchParams({ after: next })}`}
            className={`self-start text-sm ${LINK}`}
          >
            {t("shared.next")}
          </IntentLink>
        )}
      </SettingsPage>
    </SettingsScreen>
  );
}
