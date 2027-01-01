"use client";

import { Check, ChevronDown, ListFilter } from "lucide-react";
import { useRef, useState } from "react";

import { Avatar, AvatarFallback } from "@garam/design/ui/avatar";
import { Button } from "@garam/design/ui/button";
import { DateField } from "@garam/design/ui/date-field";
import { Input } from "@garam/design/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@garam/design/ui/popover";
import { cn } from "@garam/design/lib/class-names";
import { personInitials } from "@garam/design/lib/person-initials";
import type { AccessLogKind } from "@/features/orgs";
import type { MessageKey } from "@/lib/messages";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { ANY, FindField, Pick } from "../../../../_components/frame/table";
import {
  DENIED_KINDS,
  KINDS,
  MOST_WHO,
  NONE,
  PERIODS,
  addressOf,
  type Filters,
  type Period,
} from "./filters";

/** A person or a bot the log can be narrowed to. */
export type Choice = {
  grn: string;
  name: string;
  note: string;
  bot: boolean;
};

/** How long a search waits for the next letter. */
const PAUSE = 300;

const periodKey = (days: Period) => `accessLog.day${days}` as MessageKey;

export function FilterBar({
  filters,
  people,
  peopleUnread,
  show,
  automatic,
}: {
  filters: Filters;
  people: readonly Choice[];
  peopleUnread: boolean;
  show: (next: Filters) => void;
  /** How many lines nobody caused, where there are some to speak of. */
  automatic?: number;
}) {
  const t = useTranslator();
  const [open, setOpen] = useState(false);
  const [words, setWords] = useState(filters.q);
  const [held, setHeld] = useState(filters.q);
  // Back and a shared link change the address under the field.
  if (filters.q !== held) {
    setHeld(filters.q);
    setWords(filters.q);
  }
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  // A filter picked while a search still waits keeps what was typed.
  function choose(next: Partial<Filters>) {
    clearTimeout(timer.current);
    show({ ...filters, q: words, ...next });
  }
  const narrowedHere = addressOf({ ...filters, automatic: false }) !== "";

  return (
    <div data-console-filters="">
      <FindField
        label={t("accessLog.find")}
        value={words}
        onChange={(value) => {
          setWords(value);
          clearTimeout(timer.current);
          timer.current = setTimeout(
            () => show({ ...filters, q: value }),
            PAUSE,
          );
        }}
      />
      {/* A phone folds the filters under one button. */}
      <Button
        type="button"
        variant="outline"
        size="icon"
        className="size-11 md:hidden"
        aria-label={t("accessLog.filters")}
        aria-expanded={open}
        onClick={() => setOpen((on) => !on)}
      >
        <ListFilter aria-hidden />
      </Button>
      <div
        className={cn(
          "w-full flex-col items-stretch gap-2 max-md:[&>*]:!w-full md:contents",
          open ? "flex" : "hidden",
        )}
      >
        <WhoFilter
          filters={filters}
          people={people}
          unread={peopleUnread}
          choose={choose}
        />
        <EventFilter filters={filters} choose={choose} />
        <Pick
          label={t("accessLog.result")}
          all={t("accessLog.all")}
          value={filters.result ?? ANY}
          choose={(value) =>
            choose({
              result:
                value === "allowed" || value === "denied" ? value : undefined,
            })
          }
          choices={[
            { value: "allowed", label: t("accessLog.allowed") },
            { value: "denied", label: t("accessLog.denied") },
          ]}
        />
        <PeriodFilter filters={filters} choose={choose} />
        {narrowedHere && (
          <Button
            type="button"
            variant="link"
            onClick={() => {
              setWords("");
              clearTimeout(timer.current);
              show({ ...NONE, automatic: filters.automatic });
            }}
          >
            {t("accessLog.clear")}
          </Button>
        )}
      </div>
      {automatic !== undefined && (
        <span className="ml-auto flex items-center text-[13px] text-muted-foreground">
          {t(
            filters.automatic
              ? "accessLog.automaticShown"
              : "accessLog.automaticHidden",
            { count: automatic >= 1000 ? "1000+" : automatic },
          )}
          <Button
            type="button"
            variant="link"
            size="sm"
            onClick={() => choose({ automatic: !filters.automatic })}
          >
            {t(filters.automatic ? "accessLog.hide" : "accessLog.show")}
          </Button>
        </span>
      )}
    </div>
  );
}

// The button a filter opens from: it says its own name until it narrows
// the list.
function Trigger({
  label,
  said,
  ...props
}: React.ComponentProps<typeof Button> & { label: string; said?: string }) {
  return (
    <Button
      type="button"
      variant="outline"
      aria-label={said ? `${label}: ${said}` : label}
      className="h-11 justify-between gap-2 rounded-[4px] pr-2 pl-[11px] text-[13.5px] font-normal md:h-[30px]"
      {...props}
    >
      <span className="truncate">{said ?? label}</span>
      <ChevronDown aria-hidden className="text-muted-foreground" />
    </Button>
  );
}

// The two buttons a choice of several ends with.
function Answer({
  cancel,
  apply,
  blocked = false,
}: {
  cancel: () => void;
  apply: () => void;
  blocked?: boolean;
}) {
  const t = useTranslator();
  return (
    <div className="flex justify-end gap-2 pt-2">
      <Button type="button" variant="outline" size="sm" onClick={cancel}>
        {t("accessLog.cancel")}
      </Button>
      <Button type="button" size="sm" disabled={blocked} onClick={apply}>
        {t("accessLog.apply")}
      </Button>
    </div>
  );
}

const toggled = <T,>(list: readonly T[], one: T) =>
  list.includes(one) ? list.filter((each) => each !== one) : [...list, one];

const WHO_KINDS = [
  [undefined, "accessLog.all"],
  ["person", "accessLog.people"],
  ["bot", "accessLog.bots"],
] as const;

function WhoFilter({
  filters,
  people,
  unread,
  choose,
}: {
  filters: Filters;
  people: readonly Choice[];
  unread: boolean;
  choose: (next: Partial<Filters>) => void;
}) {
  const t = useTranslator();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState({
    whoKind: filters.whoKind,
    who: filters.who,
  });
  const [words, setWords] = useState("");
  const [first] = filters.who;
  const said =
    filters.who.length > 1
      ? t("accessLog.chosen", { count: filters.who.length })
      : first
        ? (people.find((one) => one.grn === first)?.name ??
          t("accessLog.chosen", { count: 1 }))
        : filters.whoKind
          ? t(
              filters.whoKind === "person"
                ? "accessLog.people"
                : "accessLog.bots",
            )
          : undefined;
  const looked = words.trim().toLocaleLowerCase();
  const listed = people.filter(
    (one) =>
      (!draft.whoKind || one.bot === (draft.whoKind === "bot")) &&
      one.name.toLocaleLowerCase().includes(looked),
  );

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        if (next) {
          setDraft({ whoKind: filters.whoKind, who: filters.who });
          setWords("");
        }
        setOpen(next);
      }}
    >
      <PopoverTrigger asChild>
        <Trigger label={t("accessLog.user")} said={said} />
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 p-3">
        <div className="mb-2 flex gap-1">
          {WHO_KINDS.map(([whoKind, key]) => (
            <Button
              key={key}
              type="button"
              size="sm"
              variant={draft.whoKind === whoKind ? "secondary" : "ghost"}
              aria-pressed={draft.whoKind === whoKind}
              onClick={() => setDraft((held) => ({ ...held, whoKind }))}
            >
              {t(key)}
            </Button>
          ))}
        </div>
        <Input
          type="search"
          aria-label={t("accessLog.findWho")}
          placeholder={t("accessLog.findWho")}
          value={words}
          onChange={(event) => setWords(event.target.value)}
        />
        {unread && (
          <p className="pt-2 text-danger">{t("accessLog.whoUnread")}</p>
        )}
        <div className="mt-1 max-h-64 overflow-y-auto">
          {listed.map((one) => (
            <label key={one.grn} className="flex items-center gap-2 py-1">
              <input
                type="checkbox"
                className="size-4 shrink-0 accent-primary"
                checked={draft.who.includes(one.grn)}
                onChange={() =>
                  setDraft((held) => ({
                    ...held,
                    who: toggled(held.who, one.grn),
                  }))
                }
              />
              <Avatar
                aria-hidden
                className={cn(
                  "size-6",
                  one.bot && "rounded-md after:rounded-md",
                )}
              >
                <AvatarFallback
                  className={cn(
                    "text-[11px] font-normal",
                    one.bot && "rounded-md",
                  )}
                >
                  {personInitials(one.name)}
                </AvatarFallback>
              </Avatar>
              <span className="truncate">{one.name}</span>
              <span className="ml-auto min-w-0 shrink-[8] truncate text-xs text-muted-foreground">
                {one.note}
              </span>
            </label>
          ))}
        </div>
        {draft.who.length > MOST_WHO && (
          <p role="alert" className="pt-2 text-danger">
            {t("accessLog.tooMany")}
          </p>
        )}
        <Answer
          cancel={() => setOpen(false)}
          blocked={draft.who.length > MOST_WHO}
          apply={() => {
            setOpen(false);
            choose(draft);
          }}
        />
      </PopoverContent>
    </Popover>
  );
}

function EventFilter({
  filters,
  choose,
}: {
  filters: Filters;
  choose: (next: Partial<Filters>) => void;
}) {
  const t = useTranslator();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState(filters.kind);
  const name = (kind: AccessLogKind) =>
    t(`accessLog.kind.${kind}` as MessageKey);
  const [first] = filters.kind;
  const said =
    filters.kind.length > 1
      ? t("accessLog.chosen", { count: filters.kind.length })
      : first && name(first);
  const box = (kind: AccessLogKind) => (
    <label key={kind} className="flex items-center gap-2 py-1">
      <input
        type="checkbox"
        className="size-4 shrink-0 accent-primary"
        checked={draft.includes(kind)}
        onChange={() => setDraft((held) => toggled(held, kind))}
      />
      {name(kind)}
    </label>
  );

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        if (next) setDraft(filters.kind);
        setOpen(next);
      }}
    >
      <PopoverTrigger asChild>
        <Trigger label={t("accessLog.event")} said={said} />
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 p-3">
        <div className="grid grid-cols-2 gap-x-3">{KINDS.map(box)}</div>
        <p className="mt-2 border-t pt-2 text-xs text-muted-foreground">
          {t("accessLog.deniedOnly")}
        </p>
        <div className="grid grid-cols-2 gap-x-3">{DENIED_KINDS.map(box)}</div>
        <Answer
          cancel={() => setOpen(false)}
          apply={() => {
            setOpen(false);
            choose({ kind: draft });
          }}
        />
      </PopoverContent>
    </Popover>
  );
}

function PeriodFilter({
  filters,
  choose,
}: {
  filters: Filters;
  choose: (next: Partial<Filters>) => void;
}) {
  const t = useTranslator();
  const language = useLocale();
  const [open, setOpen] = useState(false);
  const [dates, setDates] = useState(false);
  const [from, setFrom] = useState(filters.from ?? "");
  const [to, setTo] = useState(filters.to ?? "");
  const custom = Boolean(filters.from || filters.to);
  const day = (value: string) =>
    new Intl.DateTimeFormat(language, {
      month: "short",
      day: "numeric",
      timeZone: "UTC",
    }).format(new Date(`${value}T00:00:00Z`));
  const said = !custom
    ? filters.days === 7
      ? undefined
      : t(periodKey(filters.days))
    : filters.from && filters.to
      ? t("accessLog.range", { from: day(filters.from), to: day(filters.to) })
      : filters.from
        ? t("accessLog.since", { from: day(filters.from) })
        : t("accessLog.until", { to: day(filters.to as string) });
  const words = {
    none: t("accessLog.noDate"),
    prevMonth: t("accessLog.prevMonth"),
    nextMonth: t("accessLog.nextMonth"),
    clear: t("accessLog.clearDate"),
  };

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        if (next) {
          setDates(custom);
          setFrom(filters.from ?? "");
          setTo(filters.to ?? "");
        }
        setOpen(next);
      }}
    >
      <PopoverTrigger asChild>
        {/* The week is the period unsaid, and is what it says. */}
        <Trigger
          label={custom ? t("accessLog.dates") : t(periodKey(7))}
          said={said}
        />
      </PopoverTrigger>
      <PopoverContent align="start" className="w-64 p-2">
        {PERIODS.map((days) => {
          const chosen = !custom && filters.days === days;
          return (
            <Button
              key={days}
              type="button"
              variant="ghost"
              className="w-full justify-between font-normal"
              aria-pressed={chosen}
              onClick={() => {
                setOpen(false);
                choose({ days, from: undefined, to: undefined });
              }}
            >
              {t(periodKey(days))}
              {chosen && <Check aria-hidden />}
            </Button>
          );
        })}
        <Button
          type="button"
          variant="ghost"
          className="w-full justify-between border-t font-normal"
          aria-expanded={dates}
          onClick={() => setDates(true)}
        >
          {t("accessLog.dates")}
          {custom && <Check aria-hidden />}
        </Button>
        {dates && (
          <div className="flex flex-col gap-2 px-1 pt-2">
            {(
              [
                ["accessLog.fromDate", from, setFrom],
                ["accessLog.toDate", to, setTo],
              ] as const
            ).map(([key, value, set]) => (
              <label key={key} className="flex flex-col gap-1 text-xs">
                {t(key)}
                <DateField
                  value={value}
                  onChange={set}
                  language={language}
                  words={words}
                />
              </label>
            ))}
            <Answer
              cancel={() => setOpen(false)}
              blocked={!from && !to}
              apply={() => {
                setOpen(false);
                choose({
                  days: 7,
                  from: from || undefined,
                  to: to || undefined,
                });
              }}
            />
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
}
