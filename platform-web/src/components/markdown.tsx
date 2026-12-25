import type { Reference } from "@garam/design/lib/references";
import { Lexer, type Token, type Tokens } from "marked";
import type { ReactNode } from "react";

import { CodeBlock } from "./code-block";

/** Draws a Cowork reference (ADR-0298) as a chip. */
type Chip = (reference: Reference) => ReactNode;

/**
 * A body as Markdown, as the desktop draws it
 * (`garam-desktop/frontend/src/Markdown.tsx` in garam). The text is
 * parsed into tokens and each becomes an element; HTML in a body is
 * shown as the text it is and never becomes markup, so there is
 * nothing to sanitize afterwards. Where `chip` is given, a link to
 * `node:` or `person:` is drawn by it. It renders on the server: only a
 * code block's copy button runs in the browser. A `page` is a document
 * read on its own, set as the desktop sets one.
 */
export function Markdown({
  text,
  chip,
  page,
}: {
  text: string;
  chip?: Chip;
  page?: boolean;
}) {
  return (
    <div
      className={`flex flex-col leading-relaxed break-words ${page ? "gap-2" : "gap-3"}`}
    >
      {blocks(Lexer.lex(text, { gfm: true, breaks: true }), chip, page)}
    </div>
  );
}

/** A body's words on one line, without the marks Markdown sets. */
export function plainText(text: string): string {
  const words = (tokens: Token[]): string =>
    tokens
      .map((token) => {
        if (token.type === "list") {
          return (token as Tokens.List).items
            .map((item) => words(item.tokens))
            .join(" ");
        }
        if (token.type === "heading" || token.type === "paragraph") {
          return `${words(token.tokens ?? [])} `;
        }
        if ("tokens" in token && token.tokens) return words(token.tokens);
        if (token.type === "space" || token.type === "br") return " ";
        return "text" in token ? String(token.text) : token.raw;
      })
      .join("");
  return words(Lexer.lex(text, { gfm: true, breaks: true }))
    .replace(/\s+/g, " ")
    .trim();
}

/** The reference a link is, if it is one. */
const referenceOf = (link: Tokens.Link): Reference | undefined => {
  const m = /^(node|person):(\S+)$/.exec(link.href.trim());
  if (!m) return undefined;
  const kind = m[1] as Reference["kind"];
  return {
    kind,
    id: m[2] as string,
    name: kind === "person" ? link.text.replace(/^@/, "") : link.text,
  };
};

/** Only these reach an href; any other scheme is shown as plain text. */
const linkable = (href: string) => /^(https?:|mailto:)/i.test(href.trim());

function inline(tokens: Token[] | undefined, chip?: Chip): ReactNode[] {
  return (tokens ?? []).map((token, index) => {
    switch (token.type) {
      case "strong":
        return <strong key={index}>{inline(token.tokens, chip)}</strong>;
      case "em":
        return <em key={index}>{inline(token.tokens, chip)}</em>;
      case "del":
        return <del key={index}>{inline(token.tokens, chip)}</del>;
      case "codespan":
        return (
          <code key={index} className="rounded bg-muted px-1 py-0.5 text-xs">
            {(token as Tokens.Codespan).text}
          </code>
        );
      case "br":
        return <br key={index} />;
      case "link": {
        const link = token as Tokens.Link;
        const reference = chip && referenceOf(link);
        if (reference) return <span key={index}>{chip(reference)}</span>;
        return linkable(link.href) ? (
          <a
            key={index}
            href={link.href}
            target="_blank"
            rel="noopener noreferrer"
            className="underline underline-offset-2"
          >
            {inline(link.tokens, chip)}
          </a>
        ) : (
          <span key={index}>{inline(link.tokens, chip)}</span>
        );
      }
      case "image":
        return <span key={index}>{(token as Tokens.Image).text}</span>;
      case "escape":
      case "text": {
        const text = token as Tokens.Text;
        return text.tokens ? (
          <span key={index}>{inline(text.tokens, chip)}</span>
        ) : (
          <span key={index}>{text.text}</span>
        );
      }
      default:
        // html and anything else: the source text, as text.
        return <span key={index}>{token.raw}</span>;
    }
  });
}

/** Heading sizes, set apart from the body by size and the space above. */
// A page's headings are a step lighter than the screen's bold title and
// told apart by size (mockup S9-3, ADR-0358).
const HEADINGS = [
  "mt-5 text-[1.4375rem] leading-snug font-[550] tracking-[-0.015em]",
  "mt-4 text-lg leading-snug font-[550]",
  "mt-3 text-base font-semibold",
  "mt-2 font-semibold",
  "mt-2 font-medium",
  "mt-2 font-medium",
];

const PAGE_HEADINGS = [
  "mt-4 text-[1.4375rem] leading-snug font-[550] tracking-tight",
  "mt-3 text-lg leading-snug font-[550]",
  "mt-2 text-base font-semibold",
  "mt-1 text-sm font-semibold",
  "text-sm font-medium",
  "text-sm font-medium",
];

function blocks(tokens: Token[], chip?: Chip, page?: boolean): ReactNode[] {
  return tokens.flatMap((token, index): ReactNode[] => {
    switch (token.type) {
      case "space":
        return [];
      case "heading": {
        const heading = token as Tokens.Heading;
        const Tag = `h${heading.depth}` as "h1";
        return [
          <Tag
            key={index}
            className={(page ? PAGE_HEADINGS : HEADINGS)[heading.depth - 1]}
          >
            {inline(heading.tokens, chip)}
          </Tag>,
        ];
      }
      case "paragraph":
        return [
          <p key={index}>{inline((token as Tokens.Paragraph).tokens, chip)}</p>,
        ];
      case "text": {
        const text = token as Tokens.Text;
        return [<p key={index}>{inline(text.tokens ?? [token], chip)}</p>];
      }
      case "code":
        return [<CodeBlock key={index} text={(token as Tokens.Code).text} />];
      case "blockquote":
        return [
          <blockquote
            key={index}
            className="flex flex-col gap-2 border-l-2 pl-3 text-muted-foreground"
          >
            {blocks((token as Tokens.Blockquote).tokens, chip, page)}
          </blockquote>,
        ];
      case "hr":
        return [<hr key={index} />];
      case "list":
        return [
          <List
            key={index}
            list={token as Tokens.List}
            chip={chip}
            page={page}
          />,
        ];
      case "table": {
        const table = token as Tokens.Table;
        return [
          <div key={index} className="overflow-x-auto">
            <table className="border-collapse text-sm">
              <thead>
                <tr>
                  {table.header.map((cell, at) => (
                    <th
                      key={at}
                      className="border px-2 py-1 text-left font-medium"
                      style={{ textAlign: table.align[at] ?? undefined }}
                    >
                      {inline(cell.tokens, chip)}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {table.rows.map((row, at) => (
                  <tr key={at}>
                    {row.map((cell, to) => (
                      <td
                        key={to}
                        className="border px-2 py-1"
                        style={{ textAlign: table.align[to] ?? undefined }}
                      >
                        {inline(cell.tokens, chip)}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>,
        ];
      }
      default:
        // html and anything else: the source text, as text.
        return [<p key={index}>{token.raw}</p>];
    }
  });
}

/**
 * A list. A task item has no bullet: its box stands in the bullet's
 * place, on the line its text is on.
 */
function List({
  list,
  chip,
  page,
}: {
  list: Tokens.List;
  chip?: Chip;
  page?: boolean;
}) {
  const Tag = list.ordered ? "ol" : "ul";
  const tasks = list.items.every((item) => item.task);
  return (
    <Tag
      start={list.ordered && list.start !== "" ? list.start : undefined}
      className={
        tasks
          ? "flex flex-col gap-1"
          : `flex flex-col gap-1 pl-5 ${list.ordered ? "list-decimal" : "list-disc"}`
      }
    >
      {list.items.map((item, at) =>
        item.task ? (
          <li key={at} className="flex items-start gap-2">
            <input
              type="checkbox"
              checked={item.checked ?? false}
              disabled
              aria-label={item.text}
              className="mt-1.5 size-3.5 shrink-0 accent-primary"
            />
            <div className="flex min-w-0 flex-col gap-1">
              {blocks(item.tokens, chip, page)}
            </div>
          </li>
        ) : (
          <li key={at}>{blocks(item.tokens, chip, page)}</li>
        ),
      )}
    </Tag>
  );
}
