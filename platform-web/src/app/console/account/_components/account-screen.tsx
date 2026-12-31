"use client";

import { Button } from "@garam/design/ui/button";
import type { SignInWay } from "@/features/auth";
import { useTranslator } from "@/lib/messages/locale-context";

import { ApiUnreachable } from "../../_components/api-unreachable";
import { SignInWays } from "../../_components/account/sign-in-ways";

/**
 * The account's three things, under the line that says this browser is
 * signed in as `other` than the app, with everything that changes the
 * account held.
 */
export function AccountScreen({
  other,
  shown,
  app,
  ways,
  providers,
  methods,
  hasPassword,
  closing,
}: {
  other?: { name: string; signIn: string };
  /** The account the screen is drawn for. */
  shown: string;
  /** The account the app named. */
  app: string | null;
  /** Null where garam did not say. */
  ways: SignInWay[] | null;
  providers: string[];
  /** The site's page the ways are changed on. */
  methods: string;
  hasPassword: boolean;
  closing: React.ReactNode;
}) {
  const t = useTranslator();
  return (
    <>
      {other && (
        <div
          role="alert"
          className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-4"
        >
          <div className="min-w-0">
            <p className="font-medium">{t("console.account.other")}</p>
            <p className="text-muted-foreground wrap-anywhere">
              {t("console.account.current", { name: other.name })}
            </p>
          </div>
          {/* A route that answers with a redirect to the issuer, so no
              Link: the router would prefetch and follow it itself. */}
          <Button asChild>
            <a href={other.signIn}>{t("console.account.switch")}</a>
          </Button>
        </div>
      )}
      {ways === null ? (
        <ApiUnreachable subject={t("shell.ways.title")} />
      ) : (
        <SignInWays
          shown={shown}
          app={app}
          ways={ways}
          providers={providers}
          methods={methods}
          hasPassword={hasPassword}
          blocked={other !== undefined}
        />
      )}
      {closing}
    </>
  );
}
