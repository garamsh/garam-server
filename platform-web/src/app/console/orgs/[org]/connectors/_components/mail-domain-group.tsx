import { Banner } from "@garam/design/components/banner";
import { StatusDot } from "@/components/status-dot";
import { lookupSignInAddress } from "@/features/auth";
import {
  lookupEmailDomains,
  lookupOrgMembers,
  lookupUnownedEmail,
  slugFromGrn,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator, type Translate } from "@/lib/messages";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { IntentLink } from "../../../../_components/intent-link";
import { orgHref } from "../../../../_components/navigation";
import { RefusedRead } from "../../../../_components/refused-read";
import {
  SettingsEmpty,
  SettingsList,
  SettingsRow,
  SettingsSection,
} from "../../../../_components/settings/frame";
import { ConnectDomainDialog } from "../mail-domains/_components/connect-domain-dialog";
import {
  offeredDomain,
  readable,
} from "../mail-domains/_components/domain-name";
import { standingOf, standingWord } from "../mail-domains/_components/standing";
import { UnownedMail } from "./unowned-mail";

/**
 * The mail domains group: where the organization's bots have mail
 * (ADR-0476). Reading and changing them is one permission, so whoever is
 * answered the list may connect one. A garam with no mail service says
 * so, and the group is then not drawn. A connection that ended is left
 * out, since its name may be connected again in a row of its own. Mail
 * nobody is responsible for follows, where there is any.
 */
export async function MailDomainGroup({ org }: { org: string }) {
  const [read, unowned, address, locale] = await Promise.all([
    lookupEmailDomains(org),
    UnownedGroup({ org }),
    lookupSignInAddress(),
    readLocale(),
  ]);
  if (read.status === "unconfigured") return null;
  const t = translator(locale);
  const domains =
    read.status === "ok"
      ? read.data.domains.filter((one) => one.state !== "ended")
      : [];
  const offered = offeredDomain(address);
  return (
    <div id="mail-domains" className="scroll-mt-16">
      <SettingsSection
        id="mail-domains"
        title={t("mailDomains.title")}
        count={domains.length || undefined}
        action={
          read.status === "ok" && (
            <ConnectDomainDialog
              org={org}
              offered={
                domains.some((one) => one.name === offered)
                  ? undefined
                  : offered
              }
            />
          )
        }
      >
        {read.status === "unreachable" ? (
          <ApiUnreachable subject={t("mailDomains.subject")} />
        ) : read.status === "forbidden" ? (
          <RefusedRead subject={t("mailDomains.subject")} />
        ) : (
          <>
            {read.data.sendingStopped && (
              <Banner tone="danger" title={t("mailDomains.sendingStopped")} />
            )}
            {domains.length === 0 ? (
              <SettingsEmpty>{t("mailDomains.empty")}</SettingsEmpty>
            ) : (
              <SettingsList label={t("mailDomains.title")}>
                {domains.map((domain) => {
                  const { tone, word } = standingWord(t, standingOf(domain));
                  const name = readable(domain.name);
                  return (
                    <li key={domain.id}>
                      <SettingsRow
                        title={
                          <IntentLink
                            href={orgHref(
                              org,
                              `connectors/mail-domains/${encodeURIComponent(domain.id)}`,
                            )}
                            className="underline-offset-4 wrap-anywhere hover:underline focus-visible:underline"
                          >
                            {name}
                          </IntentLink>
                        }
                        detail={name === domain.name ? undefined : domain.name}
                      >
                        <StatusDot tone={tone} label={word} />
                      </SettingsRow>
                    </li>
                  );
                })}
              </SettingsList>
            )}
          </>
        )}
      </SettingsSection>
      {/* A refusal or an outage of the domains is told once, above. */}
      {read.status === "ok" && unowned}
    </div>
  );
}

/** The mail nobody is responsible for, or null where there is none. */
async function UnownedGroup({ org }: { org: string }) {
  const [read, locale] = await Promise.all([
    lookupUnownedEmail(org),
    readLocale(),
  ]);
  if (read.status === "unconfigured" || read.status === "forbidden") {
    return null;
  }
  const t = translator(locale);
  if (read.status === "ok" && read.data.length === 0) return null;
  return (
    <SettingsSection
      id="unowned-mail"
      title={t("botMail.unowned.title")}
      count={read.status === "ok" ? read.data.length : undefined}
    >
      {read.status === "unreachable" ? (
        <ApiUnreachable subject={t("botMail.unowned.subject")} />
      ) : (
        <UnownedMail
          org={org}
          bots={read.data.map((mail) => ({
            slug: slugFromGrn(mail.bot.grn),
            mail,
          }))}
          people={await activePeople(org, t)}
        />
      )}
    </SettingsSection>
  );
}

// Who may be made responsible: garam refuses who is suspended.
async function activePeople(org: string, t: Translate) {
  const members = await lookupOrgMembers(org);
  if (members.status !== "ok") return null;
  return members.data
    .filter((member) => member.suspendedAt === undefined)
    .map((member) => ({
      grn: member.userGrn,
      name: member.nickname ?? t("people.noName"),
    }));
}
