import type { Metadata } from "next";

import {
  API_UNREACHABLE_TITLE,
  ApiUnreachableReason,
} from "@garam/design/components/api-unreachable";
import { Banner } from "@garam/design/components/banner";
import {
  listConnectionProviders,
  listConnections,
  lookupBots,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { RefusedRead } from "../../../_components/refused-read";
import { ListPage } from "../../../_components/templates/list-page";
import { Connections } from "./_components/connections";

/** Head metadata for the connections route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("connections.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams?: Promise<{ connection?: string; result?: string }>;
};

// What garam's callback says of a connect it finished (ADR-0342).
const RESULTS = ["connected", "denied", "failed"] as const;
type Result = (typeof RESULTS)[number];

function resultOf(value: string | undefined): Result | undefined {
  return RESULTS.find((result) => result === value);
}

/**
 * The apps the organization connected (ADR-0342): whether each grant
 * still renews, who connected it, and which bots may be given its
 * access token. An administrator connects, reconnects and disconnects
 * here and chooses the bots; the page asks once whether the caller may
 * (`iam:org.update`) and leaves the controls out only on an explicit
 * deny, so the API refuses an unanswered check (ADR-0103).
 *
 * garam's callback sends the browser back here with the connection's
 * name and how the connect ended, which the page says above the list.
 */
export default async function ConnectionsPage({
  params,
  searchParams,
}: Params) {
  const [{ org }, search] = await Promise.all([params, searchParams]);
  const [connections, providers, bots, permissions, locale] = await Promise.all(
    [
      listConnections(org),
      listConnectionProviders(org),
      lookupBots(org),
      checkPermissions(org, { write: { action: "iam:org.update" } }),
      readLocale(),
    ],
  );
  const t = translator(locale);
  const title = t("connections.title");
  const subject = t("connections.subject");

  if (connections.status === "unreachable") {
    return (
      <ListPage title={title}>
        <Banner tone="warn" title={API_UNREACHABLE_TITLE}>
          <ApiUnreachableReason subject={subject} />
        </Banner>
      </ListPage>
    );
  }
  if (connections.status === "forbidden") {
    return (
      <ListPage title={title}>
        <RefusedRead subject={subject} />
      </ListPage>
    );
  }

  const result = resultOf(search?.result);
  const name = search?.connection ?? "";
  return (
    <ListPage
      title={title}
      description={t("connections.description")}
      count={connections.data.length}
    >
      {result && name && (
        <Banner
          tone={
            result === "connected"
              ? "ok"
              : result === "denied"
                ? "info"
                : "warn"
          }
          title={t(`connections.result.${result}`, { name })}
        >
          {t(`connections.result.${result}Hint`)}
        </Banner>
      )}
      <Connections
        org={org}
        locale={locale}
        connections={connections.data}
        providers={providers.status === "ok" ? providers.data : []}
        bots={bots.status === "ok" ? bots.data : undefined}
        canWrite={permissions.get("write") !== "denied"}
      />
    </ListPage>
  );
}
