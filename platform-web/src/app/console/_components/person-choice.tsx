"use client";

import { useState } from "react";

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@garam/design/ui/alert-dialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@garam/design/ui/select";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

/** A person a choice offers, by GRN. */
export type Person = { grn: string; name: string };

/**
 * One person chosen out of `people` for a bot, sent as it is chosen.
 * Where the one chosen comes to read the bot's earlier mail, `warns`, a
 * dialog says so first.
 */
export function PersonChoice({
  label,
  chosen,
  people,
  placeholder,
  warns,
  pending,
  onChoose,
}: {
  label: string;
  chosen?: Person;
  people: Person[];
  placeholder: string;
  warns: boolean;
  pending: boolean;
  onChoose: (grn: string) => void;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const [asking, setAsking] = useState<Person>();
  // Read here, not in the dialog's handler: the compiler reads what a
  // handler reads while rendering, and nobody is chosen until one is.
  const asked = asking?.grn;
  const choices =
    chosen && !people.some((one) => one.grn === chosen.grn)
      ? [...people, chosen]
      : people;
  const choose = (grn: string) => {
    const next = choices.find((one) => one.grn === grn);
    if (!next || grn === chosen?.grn) return;
    if (warns) setAsking(next);
    else onChoose(grn);
  };
  return (
    <>
      <Select
        value={chosen?.grn ?? ""}
        onValueChange={choose}
        disabled={!hydrated || pending}
      >
        <SelectTrigger aria-label={label} className="w-64 max-w-full">
          <SelectValue placeholder={placeholder}>{chosen?.name}</SelectValue>
        </SelectTrigger>
        <SelectContent position="popper">
          {choices.map((one) => (
            <SelectItem key={one.grn} value={one.grn}>
              {one.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <AlertDialog
        open={asking !== undefined}
        onOpenChange={(open) => !open && setAsking(undefined)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{label}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("connections.bot.earlierMail", { name: asking?.name ?? "" })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("shared.cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={() => asked && onChoose(asked)}>
              {t("connections.bot.change")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
