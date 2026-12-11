import type { Metadata } from "next";

import { env } from "@/env";
import { listReleases, ReleaseList, SigningKey } from "@/features/releases";

export const metadata: Metadata = { title: "Download garam" };

/** Releases are read per request window, not baked in at build time. */
export const revalidate = 60;

/**
 * Where garam and mvmd are downloaded, the desktop app included: the
 * `garam` package carries the app, and the page shows the key that
 * signs it so a download can be checked.
 */
export default async function DownloadPage() {
  const listing = await listReleases();
  return (
    <div className="mx-auto flex w-full max-w-shell flex-col gap-12 px-6 py-16">
      <header className="flex flex-col gap-3">
        <h1 className="text-3xl font-semibold text-balance">Download garam</h1>
        <p className="max-w-2xl text-pretty text-muted-foreground">
          The <code className="font-mono">garam</code> package installs the
          desktop app, the connector and the bot daemon together.
        </p>
      </header>
      <ReleaseList listing={listing} />
      <SigningKey
        fingerprint={env.GARAM_SIGNING_KEY_FINGERPRINT}
        keyUrl={
          listing.state === "ready"
            ? `${listing.baseUrl}/signing-key.asc`
            : undefined
        }
      />
    </div>
  );
}
