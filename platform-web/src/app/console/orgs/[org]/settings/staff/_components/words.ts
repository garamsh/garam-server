import type { ReadableTask } from "@/features/orgs/actions";
import type { Translate } from "@/lib/messages";

import type { Thing } from "./draft";

/** A task by its title, or as one the owner may not read. */
export function taskName(t: Translate, { id, title }: ReadableTask): string {
  return title ?? t("settings.staff.notShared", { tail: id.slice(-6) });
}

/** A team or a project by its name, or by its identifier without one. */
export function thingName({ name, id }: Thing): string {
  return name ?? id;
}

/** What of a team or a project is opened. */
export function thingOpens(t: Translate, thing: Thing): string {
  const name = thingName(thing);
  const documents = thing.opens.includes("documents");
  const bots = thing.opens.includes("bots");
  if (documents === bots) return t("settings.staff.opens.both", { name });
  return t(
    documents ? "settings.staff.opens.documents" : "settings.staff.opens.bots",
    { name },
  );
}
