import { getPublishedPage } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { PUBLISHED_STYLE } from "@/lib/published-style";

const ESCAPED: Record<string, string> = {
  "&": "&amp;",
  "<": "&lt;",
  ">": "&gt;",
  '"': "&quot;",
  "'": "&#39;",
};

const escaped = (text: string) => text.replace(/[&<>"']/g, (c) => ESCAPED[c]);

/**
 * An organization's page published at a public link (ADR-0299), read
 * with no session. It is a document written here and not a screen of
 * the app, so it carries no script (ADR-0446). The platform renders its
 * body and keeps no script, style, frame or form in it.
 */
export async function GET(
  _request: Request,
  { params }: { params: Promise<{ token: string }> },
) {
  const { token } = await params;
  const locale = await readLocale();
  const t = translator(locale);
  const read = await getPublishedPage(token);
  const [status, title, main] =
    read.status === "found"
      ? [
          200,
          read.page.name,
          `<header><p>${escaped(read.page.orgName)}</p>` +
            `<h1>${escaped(read.page.name)}</h1></header>` +
            // Rendered and sanitized by the platform (ADR-0299).
            `<article>${read.page.html}</article>`,
        ]
      : read.status === "not-found"
        ? [
            404,
            t("shared.notFoundShort"),
            `<h1>${escaped(t("shared.notFoundShort"))}</h1>`,
          ]
        : [
            502,
            "garam",
            `<p role="alert">${escaped(t("cowork.published.unreachable"))}</p>`,
          ];
  return new Response(
    `<!doctype html><html lang="${locale}"><head><meta charset="utf-8">` +
      `<meta name="viewport" content="width=device-width, initial-scale=1">` +
      `<meta name="robots" content="noindex, nofollow">` +
      `<title>${escaped(title)}</title><style>${PUBLISHED_STYLE}</style></head>` +
      `<body><main>${main}</main></body></html>`,
    {
      status,
      headers: {
        "content-type": "text/html; charset=utf-8",
        "cache-control": "private, no-store",
      },
    },
  );
}
