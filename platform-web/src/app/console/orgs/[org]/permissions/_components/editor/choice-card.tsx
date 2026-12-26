"use client";

import { PlusIcon, XIcon } from "lucide-react";
import { useId, useState } from "react";

import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { Input } from "@garam/design/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@garam/design/ui/popover";

import type { MessageKey } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

import {
  addItem,
  contextKeys,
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
  add: () => void;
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

function AddMenu({ part, entries }: { part: string; entries: Entry[] }) {
  const t = useTranslator();
  if (entries.length === 0) return null;
  const groups = [...new Set(entries.map((entry) => entry.group))];
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          variant="outline"
          className="font-normal text-muted-foreground"
          aria-label={t("permissions.editor.addTo", { part })}
        >
          <PlusIcon aria-hidden />
          {t("permissions.editor.add")}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent className="max-h-80 overflow-y-auto">
        {groups.map((group) => (
          <DropdownMenuGroup key={group ?? ""}>
            {group && <DropdownMenuLabel>{t(group)}</DropdownMenuLabel>}
            {entries
              .filter((entry) => entry.group === group)
              .map((entry) => (
                <DropdownMenuItem key={entry.key} onSelect={entry.add}>
                  {entry.label}
                </DropdownMenuItem>
              ))}
          </DropdownMenuGroup>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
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

  const targetRow = (
    part: "who" | "where",
    title: MessageKey,
    options: Option[],
  ) => {
    const held = new Set(choices[part].map(targetKey));
    return {
      title: t(title),
      chips: choices[part].map((target) => ({
        key: targetKey(target),
        label: targetLabel(t, names, part, target),
      })),
      entries: options
        .filter((option) => !held.has(targetKey(option.target)))
        .map((option): Entry => ({
          key: targetKey(option.target),
          group: `permissions.editor.group.${option.group}`,
          label: targetLabel(t, names, part, option.target),
          add: () => onPick(addItem(picking, part, option.target)),
        })),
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
      entries: names.actions
        .filter((action) => !choices.actions.includes(action))
        .map((action): Entry => ({
          key: action,
          label: actionLabel(t, action),
          add: () => onPick(addItem(picking, "actions", action)),
        })),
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
