import { Banner } from "@garam/design/components/banner";
import { StatusDot } from "@/components/status-dot";
import { lookupSignInAddress } from "@/features/auth";
import { lookupEmailDomains } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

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

/**
 * The mail domains group: where the organization's bots have mail
 * (ADR-0476). Reading and changing them is one permission, so whoever is
 * answered the list may connect one. A garam with no mail service says
 * so, and the group is then not drawn. A connection that ended is left
 * out, since its name may be connected again in a row of its own.
 */
export async function MailDomainGroup({ org }: { org: string }) {
  const [read, address, locale] = await Promise.all([
    lookupEmailDomains(org),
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
    </div>
  );
}
