// The console shell's words in Korean: a record of every English word.
import type { consoleEn } from "./console.en";

export const consoleKo: Record<keyof typeof consoleEn, string> = {
  "locale.label": "언어",
  "locale.en": "English",
  "locale.ko": "한국어",
};
