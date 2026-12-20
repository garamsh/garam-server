import type { Metadata } from "next";
import { connection } from "next/server";

import { env } from "@/env";
import {
  listReleases,
  ReleaseList,
  SigningKey,
  signingKeyUrlOf,
} from "@/features/releases";

export const metadata: Metadata = { title: "Download garam" };

/**
 * Where the desktop app is downloaded: the `garam` package carries it,
 * and the page shows the key that signs it so a download can be
 * checked.
 */
export default async function DownloadPage() {
  // Read at request time, never prerendered: an image is built without
  // the storage address, and a page baked then said "can't be read"
  // to the first visitor of every new pod. The index itself is still
  // cached for a minute by `listReleases`' fetch.
  await connection();
  const listing = await listReleases();
  return (
    <div className="mx-auto flex w-full max-w-shell flex-col gap-12 px-6 py-16">
      <header className="flex flex-col gap-3">
        <h1 className="text-3xl font-semibold text-balance">Download garam</h1>
        <p className="max-w-2xl text-pretty text-muted-foreground">
          The <code className="font-mono">garam</code> package installs the
          desktop app and the service that runs your bots on this PC.
        </p>
      </header>
      <ReleaseList listing={listing} />
      {/* How to check a download is shown only beside one to check:
          its steps start from a file's sha256 in the list. */}
      {listing.state === "ready" && listing.releases.length > 0 && (
        <SigningKey
          fingerprint={env.GARAM_SIGNING_KEY_FINGERPRINT}
          keyUrl={signingKeyUrlOf(listing.baseUrl)}
        />
      )}
    </div>
  );
}
