"use client";

import { ChevronLeft, ChevronRight, Search } from "lucide-react";

import { Input } from "@garam/design/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@garam/design/ui/select";

import { useTranslator } from "@/lib/messages/locale-context";

/** The search of a list's filter row. */
export function FindField({
  label,
  value,
  onChange,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
}) {
  return (
    <div data-console-find="">
      <Search aria-hidden size={14} />
      <Input
        type="search"
        aria-label={label}
        placeholder={label}
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    </div>
  );
}

/** The value of a filter that narrows nothing. */
export const ANY = "any";

/** A filter that says its own name until it narrows the list. */
export function Pick({
  label,
  all,
  value,
  choose,
  choices,
}: {
  label: string;
  /** The choice that narrows nothing, as the menu says it. */
  all: string;
  value: string;
  choose: (value: string) => void;
  choices: readonly { value: string; label: string }[];
}) {
  const chosen = choices.find((one) => one.value === value);
  return (
    <Select value={value} onValueChange={choose}>
      <SelectTrigger aria-label={label}>
        <SelectValue>{chosen?.label ?? label}</SelectValue>
      </SelectTrigger>
      <SelectContent position="popper" align="start">
        <SelectItem value={ANY}>{all}</SelectItem>
        {choices.map((one) => (
          <SelectItem key={one.value} value={one.value}>
            {one.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/** Which of the rows are on show, and the steps to the others. */
export function Pager({
  page,
  size,
  total,
  go,
}: {
  page: number;
  size: number;
  total: number;
  go: (page: number) => void;
}) {
  const t = useTranslator();
  return (
    <div data-console-pager="">
      <span>
        {t("console.list.range", {
          from: total === 0 ? 0 : page * size + 1,
          to: Math.min((page + 1) * size, total),
          total,
        })}
      </span>
      <button
        type="button"
        aria-label={t("console.list.previous")}
        disabled={page === 0}
        onClick={() => go(page - 1)}
        className="disabled:opacity-40"
      >
        <ChevronLeft aria-hidden size={15} />
      </button>
      <button
        type="button"
        aria-label={t("console.list.next")}
        disabled={(page + 1) * size >= total}
        onClick={() => go(page + 1)}
        className="disabled:opacity-40"
      >
        <ChevronRight aria-hidden size={15} />
      </button>
    </div>
  );
}
