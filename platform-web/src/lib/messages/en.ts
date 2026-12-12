import { botRequestsEn } from "./bot-requests.en";
import { consoleEn } from "./console.en";
import { controlEn } from "./control.en";
import { registeredBotsEn } from "./registered-bots.en";
import { sharedEn } from "./shared.en";

/** Every word of the console that is worded through the catalogue. */
export const en = {
  ...consoleEn,
  ...controlEn,
  ...registeredBotsEn,
  ...sharedEn,
  ...botRequestsEn,
} as const;

export type MessageKey = keyof typeof en;
