import { adminEn } from "./admin.en";
import { botRequestsEn } from "./bot-requests.en";
import { consoleEn } from "./console.en";
import { controlEn } from "./control.en";
import { navigationEn } from "./navigation.en";
import { peopleEn } from "./people.en";
import { chatEn } from "./chat.en";
import { coworkEn } from "./cowork.en";
import { documentsEn } from "./documents.en";
import { productsEn } from "./products.en";
import { storeEn } from "./store.en";
import { registeredBotsEn } from "./registered-bots.en";
import { shellEn } from "./shell.en";
import { sharedEn } from "./shared.en";

/** Every word of the console that is worded through the catalogue. */
export const en = {
  ...adminEn,
  ...peopleEn,
  ...consoleEn,
  ...controlEn,
  ...registeredBotsEn,
  ...sharedEn,
  ...botRequestsEn,
  ...chatEn,
  ...coworkEn,
  ...documentsEn,
  ...productsEn,
  ...storeEn,
  ...shellEn,
  ...navigationEn,
} as const;

export type MessageKey = keyof typeof en;
