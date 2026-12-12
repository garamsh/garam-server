import { botRequestsKo } from "./bot-requests.ko";
import { consoleKo } from "./console.ko";
import { controlKo } from "./control.ko";
import type { MessageKey } from "./en";
import { navigationKo } from "./navigation.ko";
import { productsKo } from "./products.ko";
import { registeredBotsKo } from "./registered-bots.ko";
import { shellKo } from "./shell.ko";
import { sharedKo } from "./shared.ko";

/** Korean for every English word, so a word missing fails the type check. */
export const ko: Record<MessageKey, string> = {
  ...consoleKo,
  ...controlKo,
  ...registeredBotsKo,
  ...sharedKo,
  ...botRequestsKo,
  ...productsKo,
  ...shellKo,
  ...navigationKo,
};
