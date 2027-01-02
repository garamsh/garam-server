"use client";

import { Plus, X } from "lucide-react";

import { Button } from "@garam/design/ui/button";
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@garam/design/ui/command";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@garam/design/ui/popover";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import type { Person } from "../person-choice";

// Keeps the entries whose name holds what was typed.
function holds(_: string, search: string, keywords: string[] = []) {
  const typed = search.trim().toLowerCase();
  return keywords.some((word) => word.toLowerCase().includes(typed)) ? 1 : 0;
}

/**
 * The people and teams that read a bot's mail beside the one who is
 * responsible, with the list of who may be added. Nothing is sent until
 * the form they stand in is saved.
 */
export function Readers({
  labelledBy,
  readers,
  people,
  teams,
  empty,
  onChange,
}: {
  labelledBy: string;
  readers: Person[];
  people: Person[];
  teams: Person[];
  /** What the list says while nobody is in it. */
  empty: string;
  onChange: (readers: Person[]) => void;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const held = new Set(readers.map((one) => one.grn));
  const without = (one: Person) =>
    onChange(readers.filter((reader) => reader.grn !== one.grn));
  const groups = [
    { heading: t("botMail.people"), choices: people },
    { heading: t("botMail.teams"), choices: teams },
  ].filter((group) => group.choices.length > 0);
  return (
    <div className="flex flex-wrap items-center gap-2">
      {readers.length === 0 ? (
        <p className="text-muted-foreground">{empty}</p>
      ) : (
        <ul aria-labelledby={labelledBy} className="contents">
          {readers.map((one) => (
            <li
              key={one.grn}
              className="flex min-h-8 items-center gap-1 rounded-md bg-accent px-2.5"
            >
              <span className="min-w-0 wrap-anywhere">{one.name}</span>
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                className="-mr-1.5"
                aria-label={t("botMail.removeReader", { name: one.name })}
                disabled={!hydrated}
                onClick={() => without(one)}
              >
                <X aria-hidden />
              </Button>
            </li>
          ))}
        </ul>
      )}
      {groups.length > 0 && (
        <Popover>
          <PopoverTrigger asChild>
            <Button
              type="button"
              variant="outline"
              size="sm"
              aria-label={t("botMail.addReader")}
              disabled={!hydrated}
            >
              <Plus aria-hidden />
              {t("botMail.add")}
            </Button>
          </PopoverTrigger>
          <PopoverContent align="start" className="w-72 p-0">
            <Command filter={holds} label={t("botMail.search")}>
              <CommandInput placeholder={t("botMail.search")} />
              <CommandList>
                <CommandEmpty>{t("botMail.noneFound")}</CommandEmpty>
                {groups.map(({ heading, choices }) => (
                  <CommandGroup key={heading} heading={heading}>
                    {choices.map((one) => (
                      <CommandItem
                        key={one.grn}
                        value={one.grn}
                        keywords={[one.name]}
                        data-checked={held.has(one.grn)}
                        onSelect={() =>
                          held.has(one.grn)
                            ? without(one)
                            : onChange([...readers, one])
                        }
                      >
                        <span className="min-w-0 wrap-anywhere">
                          {one.name}
                        </span>
                      </CommandItem>
                    ))}
                  </CommandGroup>
                ))}
              </CommandList>
            </Command>
          </PopoverContent>
        </Popover>
      )}
    </div>
  );
}
