// One chat put together from a computer's `chat.page` words (spec 10.4),
// as the phone's app does it (garam-mobile/lib/host/link/pages.dart).

/** A message, or a line where something stays on the computer. */
export type Item = {
  place: number;
  change: number;
  line?: "stays_on_host";
  id?: string;
  from?: string;
  at?: number;
  text?: string;
  textBytes?: number;
  state?: string;
  /** The ID of the word of the owner's it is. */
  sentId?: string;
};

export type Page = {
  chat: string;
  change: number;
  items: Item[];
  more: boolean;
  gone?: string[];
};

export type Part = { message: string; from: number; text: string };

const size = (text: string) => new TextEncoder().encode(text).length;

export class Pages {
  private items = new Map<string, Item>();
  /** Every item with a change up to this one is held. */
  held: number | undefined;
  private awaited: string | undefined;
  // What changed after `held` is coming page by page.
  private behind = false;
  // The lowest place up to which nothing is missing; an item below it,
  // as a change of an old one brings, is not shown.
  private floor: number | undefined;
  private awaitedOlder: string | undefined;
  private rest = new Map<string, string>();
  private reading = new Set<string>();

  /** The place to ask older items before, none where all are held. */
  get before(): number | undefined {
    return this.floor;
  }

  /** Notes the `chat.get` for the latest, or for what changed. */
  asked(id: string): void {
    this.awaited = id;
    this.behind = this.held !== undefined;
  }

  askedForOlder(id: string): void {
    this.awaitedOlder = id;
  }

  /** The byte to read the item on from, none where nothing is missing. */
  from(id: string): number | undefined {
    const item = this.items.get(id);
    if (item?.textBytes === undefined) return;
    const held = size((item.text ?? "") + (this.rest.get(id) ?? ""));
    return held < item.textBytes ? held : undefined;
  }

  askedForRest(id: string): void {
    this.reading.add(id);
  }

  /** Takes a part of a text; true where it is to be read on. */
  takePart(part: Part): boolean {
    const id = part.message;
    // One that does not go on where the held text ends is dropped.
    if (!this.reading.has(id) || this.from(id) !== part.from || !part.text) {
      return false;
    }
    this.rest.set(id, (this.rest.get(id) ?? "") + part.text);
    if (this.from(id) !== undefined) return true;
    this.reading.delete(id);
    return false;
  }

  /** Takes a page; true where more of what changed is to be asked. */
  take(page: Page, answers: string | undefined): boolean {
    for (const item of page.items) {
      const id = item.id ?? `line ${item.place}`;
      const old = this.items.get(id);
      if (old && old.change > item.change) continue;
      if (old && old.text !== item.text) this.forgetRest(id);
      this.items.set(id, item);
    }
    for (const id of page.gone ?? []) this.remove(id);
    if (answers !== undefined && answers === this.awaitedOlder) {
      this.awaitedOlder = undefined;
      this.reach(page);
    } else if (answers !== undefined && answers === this.awaited) {
      this.awaited = undefined;
      // More of a latest page is what came before it.
      if (this.behind && page.more) {
        // The change of the page's last item (spec 10.4), which a page
        // of nothing but deletions has too.
        this.held = page.change;
        return true;
      }
      if (!this.behind) this.reach(page);
      this.behind = false;
      this.held = page.change;
    } else if (
      this.held !== undefined &&
      !this.behind &&
      page.change > this.held
    ) {
      this.held = page.change;
    }
    return false;
  }

  // How far back a latest or an older page reaches.
  private reach(page: Page): void {
    const places = page.items.map((item) => item.place);
    this.floor = page.more && places.length ? Math.min(...places) : undefined;
  }

  private forgetRest(id: string): void {
    this.rest.delete(id);
    this.reading.delete(id);
  }

  remove(id: string): void {
    this.items.delete(id);
    this.forgetRest(id);
  }

  /** The items as far back as nothing is missing, the oldest first. */
  shown(): (Item & { key: string; cut: boolean })[] {
    return [...this.items]
      .filter(([, item]) => item.place >= (this.floor ?? -Infinity))
      .sort(([, a], [, b]) => a.place - b.place)
      .map(([key, item]) => ({
        ...item,
        key,
        text: (item.text ?? "") + (this.rest.get(key) ?? ""),
        cut: this.from(key) !== undefined,
      }));
  }
}
