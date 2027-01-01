import { PRIVACY_EDITIONS } from "../../_components/legal-dates";
import { inEffect } from "../../_components/legal-edition";

/**
 * How a published privacy page stands today. More than one can be
 * announced and not yet in effect at the same time.
 */
export type Standing = "upcoming" | "current" | "previous" | "past";

const inEffectEditions = () => PRIVACY_EDITIONS.filter((day) => inEffect(day));

/** The day of the text in use. */
export function editionInUse(): string {
  return inEffectEditions().at(-1) ?? PRIVACY_EDITIONS[0]!;
}

/** The day of the text that was in use before this one, if there was one. */
export function previousEdition(): string | undefined {
  return inEffectEditions().at(-2);
}

/** The days of the texts announced and not yet in effect, the next first. */
export function upcomingEditions(): readonly string[] {
  return PRIVACY_EDITIONS.filter((day) => day > editionInUse());
}

export function standingOf(day: string): Standing {
  if (day > editionInUse()) return "upcoming";
  if (day === editionInUse()) return "current";
  return day === previousEdition() ? "previous" : "past";
}
