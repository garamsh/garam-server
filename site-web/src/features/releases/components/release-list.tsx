import { Badge } from "@garam/design/ui/badge";

import type { Locale } from "@/lib/locale";

import type { ReleaseListing } from "../api/list-releases";
import type { Release, ReleaseFile } from "../schema";
import { CopyButton } from "./copy-button";

/** Each package format by the system it installs on, in the order a
 *  release lists them. */
const KIND_LABEL = {
  arch: "Arch (.pkg.tar.zst)",
  rpm: "Fedora (.rpm)",
  deb: "Debian / Ubuntu (.deb)",
};
const KIND_ORDER = ["arch", "rpm", "deb"] as const;

const WORDS = {
  en: {
    unavailable: "The release list can't be read right now. Try again later.",
    none: "No release is published yet.",
    latest: "Latest",
    prerelease: "Pre-release",
    signature: "Signature",
    copy: "Copy the sha256",
    copied: "Copied",
    earlier: (count: number) => `Earlier versions (${count})`,
  },
  ko: {
    unavailable: "지금은 출시 목록을 읽을 수 없습니다. 나중에 다시 시도하세요.",
    none: "아직 출시된 판이 없습니다.",
    latest: "최신판",
    prerelease: "시험판",
    signature: "서명",
    copy: "sha256 복사",
    copied: "복사함",
    earlier: (count: number) => `이전 버전 (${count})`,
  },
} satisfies Record<Locale, unknown>;

function size(bytes: number) {
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function byKind(files: ReleaseFile[]) {
  return [...files].sort(
    (a, b) => KIND_ORDER.indexOf(a.kind) - KIND_ORDER.indexOf(b.kind),
  );
}

function fileUrl(baseUrl: string, release: Release, name: string) {
  return `${baseUrl}/${release.version}/${name}`;
}

/** A release's version, whether it is a pre-release, and its date. */
function ReleaseTitle({
  release,
  words,
  level,
}: {
  release: Release;
  words: (typeof WORDS)[Locale];
  level: "h2" | "h3";
}) {
  const Heading = level;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
      <Heading
        id={`release-${release.version}`}
        className="font-mono text-base font-semibold"
      >
        {release.version}
      </Heading>
      {release.prerelease ? (
        <Badge variant="secondary">{words.prerelease}</Badge>
      ) : null}
      <time dateTime={release.date} className="text-muted-foreground">
        {release.date.slice(0, 10)}
      </time>
    </div>
  );
}

/** One file's size, signature and checksum, the checksum whole and
 *  copyable so it can be held against `sha256sum`'s. */
function FileFacts({
  file,
  href,
  signature,
  words,
}: {
  file: ReleaseFile;
  href: string;
  signature: string | null;
  words: (typeof WORDS)[Locale];
}) {
  return (
    <li className="flex flex-col gap-1 py-3">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm">
        <a
          href={href}
          className="py-1.5 font-mono underline underline-offset-4"
        >
          {file.name}
        </a>
        <span className="text-muted-foreground">{size(file.size)}</span>
        {signature !== null && (
          <a href={signature} className="py-1.5 underline underline-offset-4">
            {words.signature}
          </a>
        )}
      </div>
      <div className="flex items-start gap-2">
        <code className="min-w-0 flex-1 pt-1.5 font-mono text-[0.8125rem] leading-5 text-muted-foreground [overflow-wrap:anywhere]">
          sha256 {file.sha256}
        </code>
        <CopyButton
          value={file.sha256}
          label={words.copy}
          copied={words.copied}
        />
      </div>
    </li>
  );
}

/**
 * The newest release first, as the one thing to download now: a button
 * per package format, then each file's checksum. Every earlier release
 * is folded under one summary below it.
 */
export function ReleaseList({
  listing,
  locale,
}: {
  listing: ReleaseListing;
  locale: Locale;
}) {
  const words = WORDS[locale];
  if (listing.state !== "ready") {
    return (
      <p role="status" className="text-muted-foreground">
        {words.unavailable}
      </p>
    );
  }
  const [latest, ...earlier] = listing.releases;
  if (latest === undefined) {
    return (
      <p role="status" className="text-muted-foreground">
        {words.none}
      </p>
    );
  }
  const files = byKind(latest.files);
  return (
    <div className="flex flex-col gap-10">
      <section
        aria-labelledby={`release-${latest.version}`}
        className="flex flex-col gap-4 rounded-xl border p-6 max-sm:p-4"
      >
        <div className="flex flex-col gap-1">
          <p className="text-sm font-medium text-muted-foreground">
            {words.latest}
          </p>
          <ReleaseTitle release={latest} words={words} level="h2" />
        </div>
        <div className="grid gap-2 sm:grid-cols-3">
          {files.map((file) => (
            <a
              key={file.name}
              href={fileUrl(listing.baseUrl, latest, file.name)}
              className="inline-flex h-10 items-center justify-center rounded-lg border border-border px-4 text-sm font-medium transition-colors hover:bg-muted pointer-coarse:h-11"
            >
              {KIND_LABEL[file.kind]}
            </a>
          ))}
        </div>
        <ul className="divide-y divide-border/60">
          {files.map((file) => (
            <FileFacts
              key={file.name}
              file={file}
              href={fileUrl(listing.baseUrl, latest, file.name)}
              signature={
                file.signature
                  ? fileUrl(listing.baseUrl, latest, file.signature)
                  : null
              }
              words={words}
            />
          ))}
        </ul>
      </section>
      {earlier.length > 0 && (
        <details className="group rounded-xl border">
          <summary className="flex min-h-12 cursor-pointer items-center px-6 font-medium max-sm:px-4">
            {words.earlier(earlier.length)}
          </summary>
          <div className="flex flex-col gap-8 border-t px-6 py-6 max-sm:px-4">
            {earlier.map((release) => (
              <section
                key={release.version}
                aria-labelledby={`release-${release.version}`}
                className="flex flex-col gap-1"
              >
                <ReleaseTitle release={release} words={words} level="h3" />
                <ul className="divide-y divide-border/60">
                  {byKind(release.files).map((file) => (
                    <FileFacts
                      key={file.name}
                      file={file}
                      href={fileUrl(listing.baseUrl, release, file.name)}
                      signature={
                        file.signature
                          ? fileUrl(listing.baseUrl, release, file.signature)
                          : null
                      }
                      words={words}
                    />
                  ))}
                </ul>
              </section>
            ))}
          </div>
        </details>
      )}
    </div>
  );
}
