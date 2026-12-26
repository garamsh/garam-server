import type { WebCoworkPort } from "@/features/orgs/actions";

/**
 * Whether nothing at all is in a page, so that moving it to the trash
 * loses nothing: no title, line, page or file inside, comment, grant,
 * value or property of its own, and it is no template. One that cannot
 * be read is not empty.
 */
export async function nothingIn(
  port: WebCoworkPort,
  id: string,
  commentsServed: boolean,
): Promise<boolean> {
  try {
    const page = await port.getPage(id);
    const wire = port.wire(id);
    const written = page.blocks.some(
      (b) => b.type !== "hidden" && (b.type !== "p" || b.text !== ""),
    );
    if (
      written ||
      page.title.trim() ||
      wire?.kind !== "page" ||
      wire.sheet.template ||
      wire.sheet.asTemplate ||
      page.folder ||
      Object.keys(page.values).length ||
      page.sheet.length ||
      page.own?.length
    ) {
      return false;
    }
    const found = await Promise.all([
      port.listPages(id),
      port.listPages(id, { trashed: true }),
      port.sharesNow(id),
    ]);
    if (found.some((list) => list.length)) return false;
    if (!commentsServed) return true;
    for (const resolved of [false, true]) {
      const said = await port.listComments!(id, { resolved });
      if (said.comments.length || said.threads.length) return false;
    }
    return true;
  } catch {
    return false;
  }
}
