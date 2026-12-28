// The bots, the chats, what waits for the owner and the works in hand,
// as each computer says them (spec 10.4). All of it is in memory alone:
// a page that is opened again asks again.

import { CLOCK_TOLERANCE } from "@garam/remote-ts/numbers";

import type { Heard, Host, Said, Status } from "./link";
import type { Erased } from "./peers";

export type Space = { kind: string; name?: string };

export type Bot = {
  id: string;
  name: string;
  look?: string;
  state: string;
  space?: Space;
};

export type Chat = {
  id: string;
  title: string;
  bots?: string[];
  change: number;
  unread: number;
  archived?: boolean;
  last?: { text: string; at: number };
};

export type Entry = {
  id: string;
  kind: string;
  bot: string;
  chat?: string;
  space?: Space;
  sender?: { name: string };
  title?: string;
  text: string;
  at: number;
  state: "open" | "answered" | "withdrawn";
  here: boolean;
  buttons?: { const: string; title?: string; note?: string }[];
  facts?: { name: string; value: string; of?: string }[];
  /** What an answer names, so that it is of the card as it was shown. */
  digest?: string;
  answer?: { pick?: string; words?: string; device?: string; at: number };
};

export type Work = {
  id: string;
  bot: string;
  chat?: string;
  name?: string;
  done?: number;
  total?: number;
  state: string;
  startedAt?: number;
};

type Ref = { kind: string; id: string };

type View = {
  number: number;
  whole: boolean;
  page: number;
  pages: number;
  at: number;
  bots?: Bot[];
  chats?: Chat[];
  entries?: Entry[];
  entriesTotal?: number;
  works?: Work[];
  worksTotal?: number;
  have?: Ref[];
  gone?: Ref[];
};

/** Why a computer gives this browser nothing. */
export type Held = "web_off" | "released" | "limit" | "clock";

/** What is had of one computer. */
export type Of = {
  bots: Map<string, Bot>;
  chats: Map<string, Chat>;
  entries: Map<string, Entry>;
  works: Map<string, Work>;
  entriesTotal: number;
  worksTotal: number;
  /** As of when the computer said the last of it. */
  at?: number;
  held?: Held;
  /** Its clock and this one are more than 5 minutes apart. */
  skewed?: boolean;
};

// The pages of one answer that came so far.
type Answer = {
  number: number;
  pages: Set<number>;
  bots: Set<string>;
  have: Ref[];
};

type Kept = Of & {
  number?: number;
  answer?: Answer;
  /** The number of the last `live` envelope. */
  live?: number;
  /** A word was lost, so all is to be asked for. */
  behind?: boolean;
  asked: number;
};

/** A list on the screen is said to be there this often. */
export const OPEN_EVERY = 30 * 1000;

/** No two asks for all of it are closer than this. */
export const ASK_APART = 2000;

const CARDS = ["card", "task", "meeting"];

const none = (): Kept => ({
  bots: new Map(),
  chats: new Map(),
  entries: new Map(),
  works: new Map(),
  entriesTotal: 0,
  worksTotal: 0,
  asked: -Infinity,
});

export class Lists {
  private readonly of = new Map<string, Kept>();
  private connected = new Set<string>();
  private ready = false;
  private visible = false;
  private each: ReturnType<typeof setInterval> | undefined;
  // This clock was far from garam's as the stream began.
  private far = false;

  constructor(
    private readonly say: (
      to: string,
      name: Said,
      data: Record<string, unknown>,
    ) => Promise<unknown>,
    private readonly changed: () => void,
  ) {}

  get(host: string): Of | undefined {
    return this.of.get(host);
  }

  /** Takes what garam's time said of this clock. */
  clock(wrong: boolean): void {
    this.far = wrong;
    for (const kept of this.of.values()) kept.skewed = wrong;
    this.changed();
  }

  /** Asks every computer for all of it once more. */
  retry(): void {
    for (const id of this.connected) this.ask(id);
  }

  private kept(id: string): Kept {
    let kept = this.of.get(id);
    if (!kept) this.of.set(id, (kept = { ...none(), skewed: this.far }));
    return kept;
  }

  status(status: Status): void {
    const ready = status === "ready";
    if (ready === this.ready) return;
    this.ready = ready;
    // As it connects it asks for all (spec 10.4).
    if (ready) for (const id of this.connected) this.ask(id);
    this.beat();
  }

  hosts(hosts: Host[]): void {
    const listed = new Set(hosts.map((host) => host.id));
    for (const id of this.of.keys()) {
      if (!listed.has(id)) this.of.delete(id);
    }
    const before = this.connected;
    this.connected = new Set(
      hosts.filter((host) => host.connected).map((host) => host.id),
    );
    if (this.ready) {
      for (const id of this.connected) if (!before.has(id)) this.ask(id);
    }
    this.changed();
  }

  /** Says whether the lists are on the screen. */
  show(visible: boolean): void {
    if (visible === this.visible) return;
    this.visible = visible;
    if (visible) {
      for (const [id, kept] of this.of) if (kept.behind) this.ask(id);
    }
    this.beat();
  }

  close(): void {
    clearInterval(this.each);
    this.of.clear();
  }

  heard({ from, at, number, word, erased }: Heard): void {
    const kept = this.kept(from);
    const live = !["news", "erase", "receipt", "taken_back"].includes(
      word.word,
    );
    if (live && word.word !== "list.confirmed") {
      if (kept.live !== undefined && number > kept.live + 1) {
        kept.behind = true;
      }
      kept.live = number;
    }
    // What was sealed just now says what its computer's clock says.
    if (word.word === "view") {
      kept.skewed = Math.abs(Date.now() - at) > CLOCK_TOLERANCE;
    }
    if (word.word === "view") this.view(kept, at, word.data as View, erased);
    else if (word.word === "erase") this.erase(kept, word.data as never);
    else if (word.word === "receipt") this.stands(kept, word.data);
    else if (word.word === "refused") {
      const { reason } = word.data as { reason: string };
      // A browser that is served no longer keeps nothing of it (spec
      // 10.7). One that was released keeps what it has on the screen.
      if (reason === "web_off") this.drop(kept);
      if (["web_off", "released", "limit", "clock"].includes(reason)) {
        kept.held = reason as Held;
      }
    }
    if (word.word === "refused") this.stands(kept, word.data);
    if (kept.behind && this.visible) this.ask(from);
    this.changed();
  }

  // The card as it now stands, ahead of the next view (spec 10.5).
  private stands(kept: Kept, data: unknown): void {
    const { entry } = (data ?? {}) as { entry?: Entry };
    if (entry && kept.entries.has(entry.id)) kept.entries.set(entry.id, entry);
  }

  private ask(id: string): void {
    const kept = this.kept(id);
    const now = Date.now();
    if (!this.ready || now - kept.asked < ASK_APART) return;
    kept.asked = now;
    kept.behind = false;
    void this.say(id, "view.get", {}).catch(() => (kept.behind = true));
  }

  private beat(): void {
    clearInterval(this.each);
    if (!this.ready || !this.visible) return;
    const open = () => {
      for (const id of this.connected) {
        const after = this.of.get(id)?.number;
        const data = after === undefined ? {} : { after };
        void this.say(id, "view.open", data).catch(() => {});
      }
    };
    open();
    this.each = setInterval(open, OPEN_EVERY);
  }

  private view(kept: Kept, at: number, view: View, erased: Erased[]): void {
    delete kept.held;
    const passed = (id: string) =>
      erased.some((e) => at <= e.at && e.items.some((i) => i.id === id));
    const put = <T extends { id: string }>(into: Map<string, T>, of?: T[]) => {
      for (const one of of ?? []) {
        if (!passed(one.id)) into.set(one.id, one);
      }
    };
    put(kept.bots, view.bots);
    put(kept.chats, view.chats);
    put(kept.entries, view.entries);
    put(kept.works, view.works);
    for (const ref of view.gone ?? []) this.remove(kept, ref);
    kept.entriesTotal = view.entriesTotal ?? kept.entriesTotal;
    kept.worksTotal = view.worksTotal ?? kept.worksTotal;
    kept.at = view.at;

    if (kept.answer?.number !== view.number) {
      kept.answer = {
        number: view.number,
        pages: new Set(),
        bots: new Set(),
        have: [],
      };
    }
    const answer = kept.answer;
    answer.pages.add(view.page);
    for (const bot of view.bots ?? []) answer.bots.add(bot.id);
    answer.have.push(...(view.have ?? []));
    // An answer in which a page is missing deletes nothing.
    if (answer.pages.size < view.pages) return;
    kept.number = view.number;
    if (!view.whole) return;
    const has = (kinds: string[]) =>
      new Set(
        answer.have.filter((r) => kinds.includes(r.kind)).map((r) => r.id),
      );
    const only = <T>(of: Map<string, T>, ids: Set<string>) => {
      for (const id of of.keys()) if (!ids.has(id)) of.delete(id);
    };
    only(kept.chats, has(["chat", "meeting"]));
    only(kept.entries, has(CARDS));
    only(kept.works, has(["work"]));
    // `have` names no bot: a whole view gives every one there is.
    only(kept.bots, answer.bots);
  }

  private remove(kept: Kept, { kind, id }: Ref): void {
    if (kind === "bot") kept.bots.delete(id);
    else if (kind === "work") kept.works.delete(id);
    else if (CARDS.includes(kind)) kept.entries.delete(id);
    if (kind === "chat" || kind === "meeting") kept.chats.delete(id);
  }

  private erase(kept: Kept, data: { items: Ref[]; all?: boolean }): void {
    if (data.all) return this.drop(kept);
    for (const ref of data.items) this.remove(kept, ref);
  }

  private drop(kept: Kept): void {
    kept.bots.clear();
    kept.chats.clear();
    kept.entries.clear();
    kept.works.clear();
    kept.entriesTotal = 0;
    kept.worksTotal = 0;
    delete kept.at;
    delete kept.number;
    delete kept.answer;
  }
}
