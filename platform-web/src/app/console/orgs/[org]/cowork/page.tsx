import type { Metadata } from "next";
import { z } from "zod";

import {
  getOrg,
  lookupCoworkPeople,
  lookupCoworkRecentPages,
  lookupCoworkRootPages,
  lookupMyCoworkSchedule,
  lookupMyCoworkTodos,
  type CoworkAgenda,
} from "@/features/orgs";
import type { Locale } from "@/lib/locale";
import { readLocale } from "@/lib/locale-server";
import { translator, type Translate } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";
import { readTimeZone } from "@/lib/time-zone-server";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { OrgCoworkHome } from "../../../_components/cowork/cowork-home";
import { RefusedRead } from "../../../_components/refused-read";
import { ScreenPage } from "../../../_components/screen-page";

/** Head metadata for the Cowork route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("cowork.pageTitle") };
}

/**
 * The organization's Cowork home: the caller's schedules and to-dos, and
 * the pages that changed last. A read the server refused or never
 * answered is said, never shown as an empty list.
 */
export default async function CoworkHome({
  params,
}: {
  params: Promise<{ org: string }>;
}) {
  const { org } = await params;
  const [locale, timeZone] = await Promise.all([readLocale(), readTimeZone()]);
  const t = translator(locale);
  const now = new Date();
  const [found, recent, roots, schedule, todos, people, permissions] =
    await Promise.all([
      getOrg(org),
      lookupCoworkRecentPages(org),
      lookupCoworkRootPages(org),
      lookupMyCoworkSchedule(
        org,
        now,
        new Date(now.getTime() + 90 * 24 * 60 * 60 * 1000),
      ),
      lookupMyCoworkTodos(org),
      lookupCoworkPeople(org),
      checkPermissions(org, { write: { action: "iam:document.write" } }),
    ]);
  const said = (body: React.ReactNode) => (
    <ScreenPage title={t("cowork.title")}>{body}</ScreenPage>
  );
  if (
    [found, recent, roots, schedule, todos].some(
      (read) => read.status === "unreachable",
    )
  ) {
    return said(<ApiUnreachable subject={t("cowork.subject")} />);
  }
  if (recent.status !== "ok" || roots.status !== "ok") {
    return said(<RefusedRead subject={t("cowork.subject")} />);
  }

  const top = roots.data.pages
    .filter((page) => !page.reserved)
    .sort((a, b) => (a.position < b.position ? -1 : 1));
  const titles = new Map(
    [...roots.data.pages, ...recent.data.pages].map((p) => [p.id, p.title]),
  );
  const names = Object.fromEntries(people.map((one) => [one.id, one.name]));
  const entries = (read: typeof schedule) =>
    read.status === "ok" ? read.data.entries : [];

  return (
    <div data-fill className="flex min-h-0 flex-1 flex-col">
      <OrgCoworkHome
        org={org}
        pages={recent.data.pages}
        schedule={scheduleRows(
          entries(schedule),
          titles,
          now,
          locale,
          timeZone,
        )}
        todos={todoRows(entries(todos), t, locale)}
        names={names}
        after={top.at(-1)?.id}
        mayWrite={permissions.get("write") !== "denied"}
        now={now.toISOString()}
        timeZone={timeZone}
      />
    </div>
  );
}

const When = z.object({ start: z.string(), end: z.string().optional() });

/** The meetings not over yet, each with the page it is under. */
function scheduleRows(
  entries: CoworkAgenda["entries"],
  titles: Map<string, string>,
  now: Date,
  locale: Locale,
  timeZone: string,
) {
  const said = new Intl.DateTimeFormat(locale, {
    weekday: "short",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZone,
  });
  return entries.flatMap(({ page }) => {
    const when = When.safeParse(page.properties.when);
    if (!when.success) return [];
    if (Date.parse(when.data.end ?? when.data.start) < now.getTime()) return [];
    return [
      {
        id: page.id,
        title: page.title,
        when: said.format(new Date(when.data.start)),
        aside: (page.parent && titles.get(page.parent)) || "",
      },
    ];
  });
}

/** The to-dos in the server's order, each with where it stands if begun. */
function todoRows(
  entries: CoworkAgenda["entries"],
  t: Translate,
  locale: Locale,
) {
  const day = new Intl.DateTimeFormat(locale, {
    weekday: "short",
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  });
  return entries.map(({ page }) => {
    const due = When.safeParse(page.properties.due);
    const { status } = page.properties;
    return {
      id: page.id,
      title: page.title,
      // A due date is a day, which reads as that day's midnight in UTC.
      when: due.success ? day.format(new Date(due.data.start)) : "",
      aside:
        status === "doing" || status === "waiting"
          ? t(`cowork.w.status.${status}`)
          : "",
    };
  });
}
