"use client";

import { PlusIcon, XIcon } from "lucide-react";
import { useId, useState } from "react";

import { Button } from "@garam/design/ui/button";
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@garam/design/ui/command";
import { Input } from "@garam/design/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@garam/design/ui/popover";

import type { MessageKey } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

import {
  actionGroup,
  addItem,
  contextKeys,
  orderActions,
  removeItem,
  targetKey,
  whereOptions,
  whoOptions,
  withConditions,
  type EditorNames,
  type OpenPart,
  type Option,
  type Picking,
} from "./model";
import { actionLabel, keyLabel, targetLabel } from "./words";

const OPEN_WORD: Record<OpenPart, MessageKey> = {
  who: "permissions.editor.anyone",
  actions: "permissions.editor.anything",
  where: "permissions.editor.anywhere",
};

interface Chip {
  key: string;
  label: string;
}

interface Entry {
  key: string;
  group?: MessageKey;
  label: string;
  chosen: boolean;
  toggle: () => void;
}

function Chips({
  chips,
  onRemove,
}: {
  chips: Chip[];
  onRemove: (index: number) => void;
}) {
  const t = useTranslator();
  return chips.map((chip, index) => (
    <li
      key={chip.key}
      className="flex min-h-8 items-center gap-1 rounded-md bg-accent px-2.5"
    >
      <span className="min-w-0 wrap-anywhere">{chip.label}</span>
      <Button
        type="button"
        variant="ghost"
        size="icon-xs"
        className="-mr-1.5"
        aria-label={t("permissions.editor.remove", { name: chip.label })}
        onClick={() => onRemove(index)}
      >
        <XIcon aria-hidden />
      </Button>
    </li>
  ));
}

/** Keeps the entries whose label or heading holds what was typed. */
function holds(_: string, search: string, keywords: string[] = []) {
  const typed = search.trim().toLowerCase();
  return keywords.some((word) => word.toLowerCase().includes(typed)) ? 1 : 0;
}

/**
 * The list a part is picked from, searched by what is typed. It stays
 * open while picking, and picking a chosen entry takes it away.
 */
function AddMenu({ part, entries }: { part: string; entries: Entry[] }) {
  const t = useTranslator();
  if (entries.length === 0) return null;
  const groups = [...new Set(entries.map((entry) => entry.group))];
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          className="font-normal text-muted-foreground"
          aria-label={t("permissions.editor.addTo", { part })}
        >
          <PlusIcon aria-hidden />
          {t("permissions.editor.add")}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 p-0">
        <Command filter={holds} label={t("permissions.editor.search")}>
          <CommandInput placeholder={t("permissions.editor.search")} />
          <CommandList>
            <CommandEmpty>{t("permissions.editor.noneFound")}</CommandEmpty>
            {groups.map((group) => {
              const heading = group && t(group);
              return (
                <CommandGroup key={group ?? ""} heading={heading}>
                  {entries
                    .filter((entry) => entry.group === group)
                    .map((entry) => (
                      <CommandItem
                        key={entry.key}
                        value={entry.key}
                        keywords={[entry.label, heading ?? ""]}
                        data-checked={entry.chosen}
                        onSelect={entry.toggle}
                      >
                        <span className="min-w-0 wrap-anywhere">
                          {entry.label}
                        </span>
                        {entry.chosen && (
                          <span className="sr-only">
                            {t("permissions.editor.chosen")}
                          </span>
                        )}
                      </CommandItem>
                    ))}
                </CommandGroup>
              );
            })}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

function AddCondition({
  keys,
  onAdd,
}: {
  keys: string[];
  onAdd: (key: string, value: string) => void;
}) {
  const t = useTranslator();
  const id = useId();
  const [open, setOpen] = useState(false);
  const [key, setKey] = useState("");
  const [value, setValue] = useState("");
  const chosen = keys.includes(key) ? key : (keys[0] ?? "");
  if (keys.length === 0) return null;
  const add = () => {
    if (value.trim() === "") return;
    onAdd(chosen, value);
    setValue("");
    setOpen(false);
  };
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          className="font-normal text-muted-foreground"
          aria-label={t("permissions.editor.addTo", {
            part: t("permissions.editor.when"),
          })}
        >
          <PlusIcon aria-hidden />
          {t("permissions.editor.add")}
        </Button>
      </PopoverTrigger>
      <PopoverContent className="flex flex-col gap-2">
        <label htmlFor={`${id}-key`}>{t("permissions.editor.whichKey")}</label>
        <select
          id={`${id}-key`}
          value={chosen}
          onChange={(event) => setKey(event.target.value)}
          className="h-9 rounded-md border bg-background px-2"
        >
          {keys.map((one) => (
            <option key={one} value={one}>
              {keyLabel(t, one)}
            </option>
          ))}
        </select>
        <label htmlFor={`${id}-value`}>{t("permissions.editor.value")}</label>
        <Input
          id={`${id}-value`}
          value={value}
          onChange={(event) => setValue(event.target.value)}
          onKeyDown={(event) => {
            // Enter adds the condition and never saves the policy.
            if (event.key !== "Enter") return;
            event.preventDefault();
            add();
          }}
        />
        <Button type="button" onClick={add}>
          {t("permissions.editor.add")}
        </Button>
      </PopoverContent>
    </Popover>
  );
}

/**
 * What a list with no item says: that it is open to all, that an item
 * is missing, or nothing yet. It stays in place while it says nothing,
 * so what it says later is announced.
 */
function EmptyList({ open, missing }: { open?: string; missing: boolean }) {
  const t = useTranslator();
  const said = missing ? t("permissions.editor.pickOne") : open;
  return (
    <li
      className={missing ? "text-danger" : said ? undefined : "sr-only"}
      aria-live="polite"
    >
      {said}
    </li>
  );
}

function Row({
  title,
  note,
  children,
}: {
  title: string;
  note?: string;
  children: React.ReactNode;
}) {
  const id = useId();
  return (
    <div
      role="group"
      aria-labelledby={id}
      className="flex min-h-[65px] flex-col gap-2 px-5 py-4 sm:flex-row sm:items-center sm:gap-5"
    >
      <div className="w-[110px] shrink-0 text-muted-foreground">
        <span id={id}>{title}</span>
        {note && <span className="block text-xs">{note}</span>}
      </div>
      <ul className="flex min-w-0 flex-wrap items-center gap-2">{children}</ul>
    </div>
  );
}

/** Who may do what, where and when, as chips. */
export function ChoiceCard({
  picking,
  names,
  asked,
  onPick,
}: {
  picking: Picking;
  names: EditorNames;
  /** A save was asked for, so every empty list is called out. */
  asked?: boolean;
  onPick: (picking: Picking) => void;
}) {
  const t = useTranslator();
  const { choices, emptied } = picking;

  const entry = <P extends OpenPart>(
    part: P,
    item: (typeof choices)[P][number],
    at: number,
    group: MessageKey,
    key: string,
    label: string,
  ): Entry => ({
    key,
    group,
    label,
    chosen: at >= 0,
    toggle: () =>
      onPick(
        at >= 0 ? removeItem(picking, part, at) : addItem(picking, part, item),
      ),
  });

  const targetRow = (
    part: "who" | "where",
    title: MessageKey,
    options: Option[],
  ) => {
    const held = choices[part].map(targetKey);
    return {
      title: t(title),
      chips: choices[part].map((target) => ({
        key: targetKey(target),
        label: targetLabel(t, names, part, target),
      })),
      entries: options.map((option) =>
        entry(
          part,
          option.target,
          held.indexOf(targetKey(option.target)),
          `permissions.editor.group.${option.group}`,
          targetKey(option.target),
          targetLabel(t, names, part, option.target),
        ),
      ),
    };
  };

  const rows = {
    who: targetRow("who", "permissions.editor.who", whoOptions(names)),
    actions: {
      title: t("permissions.editor.actions"),
      chips: choices.actions.map((action) => ({
        key: action,
        label: actionLabel(t, action),
      })),
      entries: orderActions(names.actions).map((action) =>
        entry(
          "actions",
          action,
          choices.actions.indexOf(action),
          `permissions.editor.actionGroup.${actionGroup(action)}`,
          action,
          actionLabel(t, action),
        ),
      ),
    },
    where: targetRow("where", "permissions.editor.where", whereOptions(names)),
  };

  return (
    <div className="divide-y rounded-[10px] border bg-card">
      {(["who", "actions", "where"] as const).map((part) => (
        <Row key={part} title={rows[part].title}>
          <Chips
            chips={rows[part].chips}
            onRemove={(index) => onPick(removeItem(picking, part, index))}
          />
          {rows[part].chips.length === 0 && (
            <EmptyList
              open={emptied.has(part) ? undefined : t(OPEN_WORD[part])}
              missing={
                emptied.has(part) && (asked || !picking.untouched?.has(part))
              }
            />
          )}
          <li>
            <AddMenu part={rows[part].title} entries={rows[part].entries} />
          </li>
        </Row>
      ))}
      <Row
        title={t("permissions.editor.when")}
        note={
          choices.when.length > 1
            ? t("permissions.editor.allMustHold")
            : undefined
        }
      >
        <Chips
          chips={choices.when.map((one, at) => ({
            key: `${at}\n${one.key}\n${one.value}`,
            label: `${at > 0 ? `${t("permissions.editor.and")} ` : ""}${keyLabel(t, one.key)} = ${one.value}`,
          }))}
          onRemove={(index) =>
            onPick(
              withConditions(
                picking,
                choices.when.filter((_, at) => at !== index),
              ),
            )
          }
        />
        {choices.when.length === 0 && (
          <li className="text-[0.9375rem] text-muted-foreground">
            {t("permissions.editor.always")}
          </li>
        )}
        <li>
          <AddCondition
            keys={contextKeys(choices.actions)}
            onAdd={(key, value) =>
              onPick(withConditions(picking, [...choices.when, { key, value }]))
            }
          />
        </li>
      </Row>
    </div>
  );
}
