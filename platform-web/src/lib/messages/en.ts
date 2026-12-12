import { consoleEn } from "./console.en";
import { registeredBotsEn } from "./registered-bots.en";

/** Every word of the console that is worded through the catalogue. */
export const en = { ...consoleEn, ...registeredBotsEn } as const;

export type MessageKey = keyof typeof en;
