import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { SettingsPage } from "../../../_components/settings/frame";
import { SettingsScreen } from "../../../_components/settings/screen";
import { ClusterGroup } from "./_components/cluster-group";
import { MailDomainGroup } from "./_components/mail-domain-group";
import { ServiceGroup } from "./_components/service-group";

/** Head metadata for the connectors route; Next.js reads it by name. */
export const metadata = CONSOLE_METADATA;

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{
    connect?: string;
    register?: string;
    connection?: string;
    result?: string;
    reason?: string;
  }>;
};

/**
 * Everything the organization's bots connect through, on one screen in
 * three groups: the services they use, the clusters they run on and the
 * domains they have mail at, the last only where garam has a mail
 * service. Each group reads for itself under its own permissions.
 * The groups' identifiers are what an old address points at.
 */
export default async function ConnectorsPage({ params, searchParams }: Params) {
  const [{ org }, { connect, register, connection, result, reason }] =
    await Promise.all([params, searchParams]);
  const t = translator(await readLocale());
  const [services, clusters, mailDomains] = await Promise.all([
    ServiceGroup({ org, connection, result, reason }),
    ClusterGroup({ org, connect, register }),
    MailDomainGroup({ org }),
  ]);
  return (
    <SettingsScreen>
      <SettingsPage title={t("connections.title")}>
        <div id="services" className="scroll-mt-16">
          {services}
        </div>
        <div id="bot-clusters" className="scroll-mt-16">
          {clusters}
        </div>
        {mailDomains}
      </SettingsPage>
    </SettingsScreen>
  );
}
