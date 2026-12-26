import type { Metadata } from "next";

import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { SettingsPage } from "../../../_components/settings/frame";
import { SettingsScreen } from "../../../_components/settings/screen";
import { ClusterGroup } from "./_components/cluster-group";
import { ServiceGroup } from "./_components/service-group";

/** Head metadata for the connectors route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("connections.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{
    connect?: string;
    register?: string;
    connection?: string;
    result?: string;
  }>;
};

/**
 * Everything the organization's bots connect through, on one screen in
 * two groups: the services they use and the clusters they run on. Each
 * group reads for itself under the permissions its lists always took.
 * The groups' identifiers are what an old address points at.
 */
export default async function ConnectorsPage({ params, searchParams }: Params) {
  const [{ org }, { connect, register, connection, result }] =
    await Promise.all([params, searchParams]);
  const t = translator(await readLocale());
  const [services, clusters] = await Promise.all([
    ServiceGroup({ org, connection, result }),
    ClusterGroup({ org, connect, register }),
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
      </SettingsPage>
    </SettingsScreen>
  );
}
