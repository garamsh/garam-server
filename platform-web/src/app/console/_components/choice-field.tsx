"use client";

import { useId, useState } from "react";

import { Label } from "@garam/design/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@garam/design/ui/select";

/** A value a filter or a dialog offers, and how it is named. */
export type Choice = { value: string; label: string };

/** A choice made inside a dialog, carried as the form field `name`. */
export function ChoiceField({
  name,
  label,
  placeholder,
  choices,
}: {
  name: string;
  label: string;
  placeholder: string;
  choices: readonly Choice[];
}) {
  const id = useId();
  const [value, setValue] = useState("");
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Select value={value} onValueChange={setValue}>
        <SelectTrigger id={id} className="w-full">
          <SelectValue placeholder={placeholder} />
        </SelectTrigger>
        <SelectContent>
          {choices.map((choice) => (
            <SelectItem key={choice.value} value={choice.value}>
              {choice.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <input type="hidden" name={name} value={value} />
    </div>
  );
}
