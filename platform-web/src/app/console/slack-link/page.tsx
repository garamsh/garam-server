import type { Metadata } from "next";

import { Banner } from "@garam/design/components/banner";
import { Button } from "@garam/design/ui/button";

import { getSession } from "@/features/auth";
import { getMySlackLink, getOrg } from "@/features/orgs";
import { appAccountOf } from "@/lib/account-path";
import { readLocale } from "@/lib/locale-server";
import { translator, type Translate } from "@/lib/messages";
import { signInAgainPath } from "@/lib/sign-in-path";

import { ApiUnreachable } from "../_components/api-unreachable";
import { PageHeader } from "../_components/page-header";
import { StartForm } from "./_components/start-form";

const PATH = "/console/slack-link";

export async function generateMetadata(): Promise<Metadata> {
  return {
    title: `${translator(await readLocale())("slackLink.title")} — garam`,
  };
}

type Props = {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

const SLUG = /^[a-z0-9-]{1,64}$/;

const WHY_NOT = [
  "slack_other_workspace",
  "slack_denied",
  "slack_account_taken",
  "slack_link_expired",
  "slack_no_answer",
] as const;

/** What the page says of a try that ended with `result`, null of none. */
function whyNot(t: Translate, result: unknown, org: string): string | null {
  if (typeof result !== "string" || result === "linked") return null;
  const known = WHY_NOT.find((why) => why === result);
  return known ? t(`slackLink.${known}`, { org }) : "";
}

/**
 * Where a member links their own Slack account (ADR-0478 decision 5). The
 * app opens it with `?org=` and `?account=`, its own user, and Slack's
 * sign-in ends here with `?org=` and `?result=`. Where this browser is
 * signed in as another than the app, the page says so and links nobody.
 * Whether an account is linked is read from garam and never from the
 * address, which anyone can write.
 */
export default async function SlackLinkPage({ searchParams }: Props) {
  const params = await searchParams;
  const t = translator(await readLocale());
  const title = t("slackLink.title");
  const slug = typeof params.org === "string" ? params.org : "";
  if (!SLUG.test(slug)) {
    // A try this browser did not begin names no organization.
    return (
      <Page title={title}>
        <Banner tone="danger" title={t("slackLink.failed")}>
          {t("slackLink.slack_link_expired")} {t("slackLink.startInApp")}
        </Banner>
      </Page>
    );
  }
  const [session, org, link] = await Promise.all([
    getSession(),
    getOrg(slug),
    getMySlackLink(slug),
  ]);
  if (
    session.status !== "signed-in" ||
    org.status !== "ok" ||
    link.status !== "ok"
  ) {
    return (
      <Page title={title}>
        <ApiUnreachable subject={t("slackLink.subject")} />
      </Page>
    );
  }
  const { user } = session;
  const app = appAccountOf(params.account);
  if (app !== null && app !== user.grn) {
    const back = new URLSearchParams({ org: slug, account: app });
    return (
      <Page title={title}>
        <Banner
          tone="warn"
          title={t("console.account.other")}
          action={
            // A route that answers with a redirect to the issuer, so no
            // Link: the router would prefetch and follow it itself.
            <Button asChild>
              <a href={signInAgainPath(`${PATH}?${back}`)}>
                {t("console.account.switch")}
              </a>
            </Button>
          }
        >
          {t("console.account.current", { name: user.nickname })}
        </Banner>
      </Page>
    );
  }
  const name = org.data.name;
  const { connected, linked } = link.data;
  if (linked) {
    return (
      <Page title={title}>
        <Banner
          tone="ok"
          title={
            linked.name
              ? t("slackLink.linkedNamed", { name: linked.name })
              : t("slackLink.linked")
          }
        >
          {t("slackLink.back")}
        </Banner>
      </Page>
    );
  }
  if (!connected) {
    return (
      <Page title={title}>
        <Banner tone="info" title={t("slackLink.notConnected", { org: name })}>
          {t("slackLink.notConnectedBody")}
        </Banner>
      </Page>
    );
  }
  const why = whyNot(t, params.result, name);
  return (
    <Page
      title={title}
      description={t("slackLink.body", { org: name, who: user.nickname })}
    >
      {why !== null && (
        <Banner tone="danger" title={t("slackLink.failed")}>
          {why}
        </Banner>
      )}
      <p className="text-muted-foreground">{t("slackLink.asks")}</p>
      <StartForm org={slug} shown={user.grn} again={why !== null} />
    </Page>
  );
}

function Page({
  title,
  description,
  children,
}: {
  title: string;
  description?: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex flex-col gap-6">
      <PageHeader title={title} description={description} />
      {children}
    </div>
  );
}
