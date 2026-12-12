import { botRequestsEn } from "./bot-requests.en";
import { consoleEn } from "./console.en";
import { controlEn } from "./control.en";
import { navigationEn } from "./navigation.en";
import { productsEn } from "./products.en";
import { registeredBotsEn } from "./registered-bots.en";
import { shellEn } from "./shell.en";
import { sharedEn } from "./shared.en";

/** Every word of the console that is worded through the catalogue. */
export const en = {
  ...consoleEn,
  ...controlEn,
  ...registeredBotsEn,
  ...sharedEn,
  ...botRequestsEn,
  ...productsEn,
  ...shellEn,
  ...navigationEn,
} as const;

export type MessageKey = keyof typeof en;
