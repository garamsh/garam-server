import Link from "next/link";

/** The other language's version of the same page. */
type Other = { href: string; label: string; lang: "en" | "ko" };

/**
 * A public page of plain sections: the privacy page, the terms and the
 * help page, in
 * English at `/<page>` and Korean at `/<page>/ko`, and links to its
 * other language and the home page in its own.
 *
 * The column is a fixed 40rem, not a width in `ch`: a `ch` is the
 * width of the font's zero, which changes when the web font replaces
 * the fallback, and the centred column then moved sideways under the
 * reader (a layout shift of 0.307 at 768px). At 16px that is about 75
 * Latin characters or 40 Hangul a line. Korean breaks between words,
 * not inside one.
 */
export function LegalPage({
  lang,
  title,
  other,
  home,
  children,
}: {
  lang: "en" | "ko";
  title: string;
  other: Other;
  home: string;
  children: React.ReactNode;
}) {
  return (
    <main
      lang={lang}
      className={`mx-auto flex w-full max-w-[40rem] flex-1 flex-col gap-10 px-6 py-14 text-base ${
        lang === "ko"
          ? "leading-7 break-keep [overflow-wrap:anywhere]"
          : "leading-[1.625rem]"
      }`}
    >
      <div className="flex items-baseline justify-between gap-4">
        <h1 className="font-heading text-[1.75rem] leading-tight font-bold">
          {title}
        </h1>
        <Link
          className="text-sm text-muted-foreground underline"
          href={other.href}
          hrefLang={other.lang}
          lang={other.lang}
        >
          {other.label}
        </Link>
      </div>
      {children}
      <p>
        <Link className="underline" href={`/${lang}`}>
          {home}
        </Link>
      </p>
    </main>
  );
}

/** One titled part of a legal page, at `#<id>` where it has one. */
export function Part({
  id,
  title,
  children,
}: {
  id?: string;
  title: string;
  children: React.ReactNode;
}) {
  return (
    <section className="flex flex-col gap-3">
      <h2 id={id} className="scroll-mt-6 text-xl leading-7 font-semibold">
        {title}
      </h2>
      {children}
    </section>
  );
}

/** The points of one part. */
export function List({ children }: { children: React.ReactNode }) {
  return <ul className="flex list-disc flex-col gap-2 pl-5">{children}</ul>;
}

/** What a cookie is for and how long it stays, one row each. */
export function CookieTable({
  head,
  rows,
}: {
  head: [string, string, string];
  rows: [string, string, string][];
}) {
  return (
    <table className="w-full text-left text-sm">
      <thead className="text-muted-foreground">
        <tr>
          {head.map((cell) => (
            <th key={cell} scope="col" className="py-1.5 pr-4 font-medium">
              {cell}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.map(([name, what, kept]) => (
          <tr key={name} className="border-t align-top">
            <td className="py-1.5 pr-4 font-mono">{name}</td>
            <td className="py-1.5 pr-4">{what}</td>
            <td className="py-1.5">{kept}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
