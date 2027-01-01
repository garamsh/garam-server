import { z } from "zod";

// What a new bot was to be given and was not, kept by the tab that made
// it. It is never carried in an address: anyone can write one, and
// "Try again" would give a bot what nobody selected for it.

const Kept = z.object({
  connections: z.array(z.string()),
  team: z.object({ value: z.string(), name: z.string() }).optional(),
});

export type KeptParts = z.infer<typeof Kept>;

const key = (org: string, bot: string) => `garam.bot-parts.${org}.${bot}`;
const listeners = new Set<() => void>();

export function subscribeKeptParts(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** The bot's entry as stored, or null where there is none to read. */
export function storedParts(org: string, bot: string): string | null {
  try {
    return window.sessionStorage.getItem(key(org, bot));
  } catch {
    return null;
  }
}

export function parseParts(stored: string | null): KeptParts | null {
  if (stored === null) return null;
  try {
    return Kept.parse(JSON.parse(stored));
  } catch {
    return null;
  }
}

/**
 * Keeps what is left to give, or forgets the bot where nothing is.
 * Answers false where something is left and the tab cannot keep it.
 */
export function keepParts(org: string, bot: string, parts: KeptParts): boolean {
  const none = parts.connections.length === 0 && !parts.team;
  try {
    if (none) {
      window.sessionStorage.removeItem(key(org, bot));
    } else {
      window.sessionStorage.setItem(key(org, bot), JSON.stringify(parts));
    }
  } catch {
    return none;
  }
  for (const listener of listeners) listener();
  return true;
}
