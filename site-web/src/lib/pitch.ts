import type { Locale } from "./locale";

/**
 * The one sentence garam says of itself (ADR-0361): the landing page's
 * heading, the description of a page that has none of its own and the
 * text of the share picture.
 */
export const PITCH: Record<Locale, string> = {
  en: "Make bots on your PC and work together with them.",
  ko: "PC에서 봇을 만들고, 봇과 함께 일하세요.",
};
