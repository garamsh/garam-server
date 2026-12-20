import type { Metadata } from "next";
import Link from "next/link";
import { Button } from "@garam/design/ui/button";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from "@garam/design/ui/card";

import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../_components/api-unreachable";
import { listConsoleOrgs } from "../_components/console-orgs";
import { OrgTile } from "../_components/org-tile";
import { ListPage } from "../_components/templates/list-page";
import { JoinByInvitationForm } from "./_components/join-by-invitation-form";

/** Head metadata for the organizations route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("orgs.pageTitle") };
}

/**
 * The console's first screen: every organization the caller belongs to.
 * One who belongs to none, as a new account does, is offered the two
 * ways into one side by side (#2460 §9): create one, or join by the
 * invitation link someone sent.
 */
export default async function OrgsPage() {
  const t = translator(await readLocale());
  const orgs = await listConsoleOrgs();

  if (orgs.status === "unreachable") {
    return (
      <ListPage title={t("orgs.title")}>
        <ApiUnreachable subject={t("orgs.subject")} />
      </ListPage>
    );
  }

  return (
    <ListPage
      title={t("orgs.title")}
      primaryAction={
        orgs.orgs.length > 0 && (
          <Button asChild>
            <Link href="/console/orgs/new">{t("orgs.new")}</Link>
          </Button>
        )
      }
    >
      {orgs.orgs.length === 0 ? (
        <div className="grid gap-4 md:grid-cols-2">
          <Card>
            <CardHeader>
              <CardTitle>{t("orgs.createCard")}</CardTitle>
            </CardHeader>
            <CardContent>
              <Button asChild>
                <Link href="/console/orgs/new">{t("orgs.create")}</Link>
              </Button>
            </CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle>{t("orgs.joinCard")}</CardTitle>
            </CardHeader>
            <CardContent>
              <JoinByInvitationForm />
            </CardContent>
          </Card>
        </div>
      ) : (
        <ul className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
          {orgs.orgs.map((org) => (
            <li key={org.slug}>
              <Link href={`/console/orgs/${org.slug}`} className="block">
                <Card className="flex-row items-center gap-3 p-4 transition-colors hover:border-ring">
                  <OrgTile name={org.name} size="lg" />
                  <CardTitle className="min-w-0 truncate">{org.name}</CardTitle>
                </Card>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </ListPage>
  );
}
