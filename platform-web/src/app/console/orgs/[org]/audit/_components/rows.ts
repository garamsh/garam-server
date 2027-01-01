import "server-only";

import type { AccessLogLine } from "@/features/orgs";
import { parseGrn } from "@/lib/grn";
import type { Locale } from "@/lib/locale";
import { readLocale } from "@/lib/locale-server";
import { translator, type Translate } from "@/lib/messages";
import { staffReadItem } from "@/lib/staff-read-item";
import { readTimeZone } from "@/lib/time-zone-server";

import { eventWords, worded } from "./words";

/** One line as the table shows it, worded on the server. */
export type Row = {
  id: string;
  at: string;
  when: string;
  /** The time as a phone shows it: today's by the clock alone. */
  brief: string;
  who: string;
  /** Whose bot the one who did it is. */
  whose?: string;
  bot: boolean;
  event: string;
  item: string;
  /** Of a call of a connection: the tool, who allowed it and how it ended. */
  call?: string;
  result: string;
  /** The refusal as it ends a phone's sentence. */
  refusal?: string;
  denied: boolean;
  undone: boolean;
};

/** The words of a request, and how its times are said. */
export async function readWording() {
  const [locale, timeZone] = await Promise.all([readLocale(), readTimeZone()]);
  return { locale, timeZone, t: translator(locale) };
}

export type Wording = Awaited<ReturnType<typeof readWording>>;

// A time as today's, yesterday's or an earlier day's.
function clock(
  t: Translate,
  locale: Locale,
  timeZone: string,
  now = Date.now(),
) {
  const day = new Intl.DateTimeFormat("en-CA", { timeZone });
  const time = new Intl.DateTimeFormat(locale, {
    timeZone,
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  });
  const date = (at: Date) =>
    new Intl.DateTimeFormat(locale, {
      timeZone,
      month: "short",
      day: "numeric",
      ...(day.format(at).slice(0, 4) !== day.format(now).slice(0, 4) && {
        year: "numeric",
      }),
    }).format(at);
  const today = day.format(now);
  // Yesterday is the day before today's date, whatever its hours were.
  const yesterday = new Date(Date.parse(`${today}T00:00:00Z`) - 86_400_000)
    .toISOString()
    .slice(0, 10);
  return {
    date: (at: string) => date(new Date(at)),
    brief: (at: string) => {
      const then = new Date(at);
      return day.format(then) === today ? time.format(then) : undefined;
    },
    when: (at: string) => {
      const then = new Date(at);
      const said = { time: time.format(then) };
      const of = day.format(then);
      if (of === today) return t("accessLog.today", said);
      if (of === yesterday) return t("accessLog.yesterday", said);
      return t("accessLog.at", { ...said, date: date(then) });
    },
  };
}

// Who did it, by name, or by what it is where no name is answered.
function actorName(t: Translate, who: AccessLogLine["who"]): string {
  if (who.kind === "garam") return t("accessLog.garam");
  if (who.name) return who.name;
  switch (who.kind) {
    case "staff":
      return t("accessLog.staff");
    case "person":
      return t("accessLog.someone");
    case "bot":
      return t("accessLog.aBot");
    case "machine":
      return t("accessLog.aConnector");
    default:
      return t("accessLog.unknown");
  }
}

// What it was done to. An item the reader may not read comes without a
// name, and is said by the kind of line alone.
function itemName(
  t: Translate,
  line: AccessLogLine,
  organization: string,
): string {
  const { item } = line;
  if (line.kind === "staff") return staffReadItem(t, item, organization);
  if (item && parseGrn(item.grn)?.serviceType === "org") {
    return t("accessLog.allOf", { org: organization });
  }
  return item?.name ?? worded(t, `accessLog.one.${line.kind}`) ?? "";
}

// A state the console has no words for is left out.
function callWords(
  t: Translate,
  call: AccessLogLine["call"],
): string | undefined {
  if (!call) return undefined;
  const { allowedBy, state } = call;
  return [
    call.tool,
    allowedBy &&
      t("accessLog.call.allowedBy", {
        name: allowedBy.name || t("accessLog.someone"),
      }),
    state && worded(t, `accessLog.call.state.${state}`),
  ]
    .filter(Boolean)
    .join(", ");
}

export function timesOf({ t, locale, timeZone }: Wording) {
  return clock(t, locale, timeZone);
}

/** `lines` as rows of the table. */
export function rowsOf(
  lines: readonly AccessLogLine[],
  organization: string,
  wording: Wording,
): Row[] {
  const { t } = wording;
  const times = timesOf(wording);
  return lines.map((line) => {
    const denied = line.result === "denied";
    const count = line.count ?? 1;
    const when = times.when(line.at);
    return {
      id: line.id,
      at: line.at,
      when,
      brief: times.brief(line.at) ?? when,
      who: actorName(t, line.who),
      whose: line.owner?.name
        ? t("accessLog.botOf", { owner: line.owner.name })
        : undefined,
      bot: line.who.kind === "bot",
      event: eventWords(t, line),
      item: itemName(t, line, organization),
      call: callWords(t, line.call),
      result: !denied
        ? t("accessLog.allowed")
        : count > 1
          ? t("accessLog.deniedTimes", { count })
          : t("accessLog.denied"),
      refusal: !denied
        ? undefined
        : count > 1
          ? t("accessLog.endsDeniedTimes", { count })
          : t("accessLog.endsDenied"),
      denied,
      undone: line.undoneBy !== undefined,
    };
  });
}
