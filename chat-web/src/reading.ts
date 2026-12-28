// The chat that is open: what is asked of its computer for it, and what
// the computer's words leave of it (spec 10.4).

import type { Heard, Said } from "./link";
import { OPEN_EVERY } from "./lists";
import { Pages, type Page, type Part } from "./pages";

type Say = (
  to: string,
  name: Said,
  data: Record<string, unknown>,
  named: (id: string) => void,
) => Promise<unknown>;

const LIVE = ["view", "chat.page", "message.part", "steps", "refused"];

export class Reading {
  pages = new Pages();
  /** The latest page came. */
  loaded = false;
  /** The computer serves no such chat, or it was erased. */
  gone = false;
  private on = false;
  private visible = false;
  private each: ReturnType<typeof setInterval> | undefined;
  private live: number | undefined;
  private read = -1;
  // The asks that were not answered, by the IDs of their words.
  private readonly asks = new Set<string>();

  constructor(
    readonly host: string,
    readonly chat: string,
    private readonly say: Say,
    private readonly changed: () => void,
  ) {}

  /** Says whether its computer can be asked now. */
  connect(on: boolean): void {
    if (on === this.on) return;
    this.on = on;
    if (on) this.get();
    this.beat();
  }

  show(visible: boolean): void {
    if (visible === this.visible) return;
    this.visible = visible;
    this.beat();
    this.saw();
  }

  close(): void {
    clearInterval(this.each);
    this.on = false;
  }

  /** Asks once more for what it does not have. */
  retry(): void {
    this.get();
  }

  older(): void {
    const before = this.pages.before;
    if (before === undefined) return;
    void this.ask("chat.get", { before }, (id) => this.pages.askedForOlder(id));
  }

  /** Reads a cut text on. */
  more(message: string): void {
    const from = this.pages.from(message);
    if (from === undefined) return;
    this.pages.askedForRest(message);
    void this.ask("message.get", { message, from });
  }

  heard({ from, at, number, word, erased }: Heard): void {
    if (from !== this.host) return;
    if (LIVE.includes(word.word)) {
      // A lost word may have been a page of this chat.
      const lost = this.live !== undefined && number > this.live + 1;
      this.live = number;
      if (lost && this.loaded) this.get();
    }
    if (word.word === "chat.page") {
      const page = word.data as Page;
      if (page.chat !== this.chat) return;
      const passed = (id: string | undefined) =>
        erased.some((e) => at <= e.at && e.items.some((i) => i.id === id));
      if (passed(this.chat)) return;
      const items = page.items.filter((item) => !passed(item.id));
      this.loaded = true;
      this.gone = false;
      if (this.pages.take({ ...page, items }, word.answers)) this.get();
      this.saw();
    } else if (word.word === "message.part") {
      const part = word.data as Part;
      if (this.pages.takePart(part)) this.more(part.message);
    } else if (word.word === "erase") {
      const data = word.data as {
        items: { kind: string; id: string }[];
        all?: boolean;
      };
      if (data.all) this.drop();
      for (const { kind, id } of data.items) {
        if (kind === "message") this.pages.remove(id);
        else if (id === this.chat) this.drop();
      }
    } else if (word.word === "refused") {
      const { reason } = word.data as { reason: string };
      // A browser that is served no longer keeps nothing of it.
      if (reason === "web_off") this.forget();
      else if (reason === "unknown" && this.asks.has(word.answers ?? "")) {
        this.drop();
      }
    }
    this.changed();
  }

  private forget(): void {
    this.pages = new Pages();
    this.loaded = false;
    this.read = -1;
  }

  private drop(): void {
    this.forget();
    this.gone = true;
  }

  private async ask(
    name: Said,
    data: Record<string, unknown>,
    named: (id: string) => void = () => {},
  ): Promise<void> {
    if (!this.on) return;
    try {
      const asked = { chat: this.chat, ...data };
      await this.say(this.host, name, asked, (id) => {
        this.asks.add(id);
        named(id);
      });
    } catch {
      // The next beat, or the person, asks again.
      return;
    }
  }

  private after(): Record<string, unknown> {
    const after = this.pages.held;
    return after === undefined ? {} : { after };
  }

  private get(): void {
    void this.ask("chat.get", this.after(), (id) => this.pages.asked(id));
  }

  private beat(): void {
    clearInterval(this.each);
    if (!this.on || !this.visible) return;
    const open = () => void this.ask("chat.open", this.after());
    open();
    this.each = setInterval(open, OPEN_EVERY);
  }

  // Says how far the person has seen the chat.
  private saw(): void {
    if (!this.on || !this.visible) return;
    const last = this.pages.shown().at(-1)?.place;
    if (last === undefined || last <= this.read) return;
    this.read = last;
    void this.ask("chat.read", { place: last });
  }
}
