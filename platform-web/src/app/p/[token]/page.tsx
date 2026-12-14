import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { getPublishedPage } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

/**
 * Head metadata for a published page. The path is the token, so no
 * link followed from here sends it on as a referrer, and the page is
 * not offered to search engines.
 */
export const metadata: Metadata = {
  referrer: "no-referrer",
  robots: { index: false, follow: false },
};

type Params = { params: Promise<{ token: string }> };

/**
 * An organization's page published at a public link (ADR-0299), read
 * with no session and outside the console. The platform renders its
 * body and keeps no script, style, frame or form in it, so what is
 * shown runs nothing.
 */
export default async function PublishedPage({ params }: Params) {
  const { token } = await params;
  const t = translator(await readLocale());
  const read = await getPublishedPage(token);
  if (read.status === "not-found") notFound();
  if (read.status === "unreachable") {
    return (
      <main className="mx-auto flex max-w-3xl flex-col gap-4 px-6 py-12">
        <p role="alert">{t("cowork.published.unreachable")}</p>
      </main>
    );
  }
  const { page } = read;
  return (
    <main className="mx-auto flex max-w-3xl flex-col gap-6 px-6 py-12">
      <header className="flex flex-col gap-1">
        <p className="text-sm text-muted-foreground">{page.orgName}</p>
        <h1 className="text-3xl font-semibold">{page.name}</h1>
      </header>
      <article
        className="flex flex-col gap-3 leading-relaxed [&_a]:underline [&_blockquote]:border-l-2 [&_blockquote]:pl-4 [&_blockquote]:text-muted-foreground [&_h1]:text-2xl [&_h1]:font-semibold [&_h2]:text-xl [&_h2]:font-semibold [&_h3]:text-lg [&_h3]:font-medium [&_ol]:list-decimal [&_ol]:pl-6 [&_pre]:overflow-x-auto [&_pre]:rounded-md [&_pre]:bg-muted [&_pre]:p-4 [&_table]:border-collapse [&_td]:border [&_td]:px-2 [&_th]:border [&_th]:px-2 [&_ul]:list-disc [&_ul]:pl-6"
        // Rendered and sanitized by the platform (ADR-0299).
        dangerouslySetInnerHTML={{ __html: page.html }}
      />
    </main>
  );
}
