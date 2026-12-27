import type { Metadata } from "next";
import { headers } from "next/headers";
import { connection } from "next/server";

import { env } from "@/env";
import {
  distroOf,
  InstallCommand,
  isRepositoryPublished,
  listReleases,
  ReleaseList,
  SigningKey,
  signingKeyUrlOf,
} from "@/features/releases";
import { languageAddress, type Locale } from "@/lib/locale";
import { readAddressLocale, readLocale } from "@/lib/locale-server";
import { pageMetadata } from "@/lib/page-metadata";

const WORDS: Record<
  Locale,
  {
    title: string;
    /** `lead` as plain text, for the page's head. */
    description: string;
    lead: React.ReactNode;
    files: string;
  }
> = {
  en: {
    title: "Download garam",
    description:
      "The garam package installs the desktop app and the service that runs your bots on this PC.",
    files: "Download package files",
    lead: (
      <>
        The <code className="font-mono">garam</code> package installs the
        desktop app and the service that runs your bots on this PC.
      </>
    ),
  },
  ko: {
    title: "garam 내려받기",
    description:
      "garam 패키지가 데스크톱 앱과, 이 PC에서 봇을 돌리는 서비스를 설치합니다.",
    files: "패키지 파일 내려받기",
    lead: (
      <>
        <code className="font-mono">garam</code> 패키지가 데스크톱 앱과, 이
        PC에서 봇을 돌리는 서비스를 설치합니다.
      </>
    ),
  },
};

/** Head metadata in the visitor's language; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  const locale = await readLocale();
  const { title, description } = WORDS[locale];
  const path = languageAddress("/download", await readAddressLocale());
  return pageMetadata({ path, locale, title, description });
}

/**
 * Where the desktop app is downloaded: the `garam` package carries it.
 * Once the package repositories exist, the command that registers one
 * comes first and the files are folded under it; until then the files
 * are the page. Beside them is the key that signs them, so a download
 * can be checked. It is in the visitor's language (ADR-0361).
 */
export default async function DownloadPage() {
  // Read at request time, never prerendered: an image is built without
  // the storage address, and a page baked then said "can't be read"
  // to the first visitor of every new pod. The index itself is still
  // cached for a minute by `listReleases`' fetch.
  await connection();
  const [listing, published, locale, sent] = await Promise.all([
    listReleases(),
    isRepositoryPublished(),
    readLocale(),
    headers(),
  ]);
  const words = WORDS[locale];
  const files = (
    <>
      <ReleaseList listing={listing} locale={locale} />
      {/* How to check a download is shown only beside one to check:
          its steps start from a file's sha256 in the list. */}
      {listing.state === "ready" && listing.releases.length > 0 && (
        <SigningKey
          fingerprint={env.GARAM_SIGNING_KEY_FINGERPRINT}
          keyUrl={signingKeyUrlOf(listing.baseUrl)}
          locale={locale}
        />
      )}
    </>
  );
  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-12 px-6 py-16 max-sm:py-10">
      <header className="flex flex-col gap-3">
        <h1 className="text-[1.75rem] leading-tight font-bold text-balance">
          {words.title}
        </h1>
        <p className="text-base text-pretty text-muted-foreground break-keep">
          {words.lead}
        </p>
      </header>
      {published ? (
        <>
          <InstallCommand
            distro={distroOf(sent.get("user-agent"))}
            locale={locale}
          />
          <details className="min-w-0">
            <summary className="cursor-pointer py-3 font-medium">
              {words.files}
            </summary>
            <div className="flex flex-col gap-12 pt-4">{files}</div>
          </details>
        </>
      ) : (
        files
      )}
    </div>
  );
}
