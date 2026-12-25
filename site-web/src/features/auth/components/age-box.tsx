import { type RefObject, useId } from "react";

import { FieldError } from "@garam/design/ui/field";

import type { Locale } from "@/lib/locale";

import { AUTH_WORDS } from "../words";

/**
 * The box a person confirms the age an account takes with. `refused`
 * says why nothing was sent, once somebody tried without it.
 */
export function AgeBox({
  box,
  confirmed,
  onChange,
  refused,
  locale,
}: {
  box: RefObject<HTMLInputElement | null>;
  confirmed: boolean;
  onChange: (confirmed: boolean) => void;
  refused: boolean;
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  const errorId = useId();
  return (
    <div className="flex flex-col gap-1.5">
      <label className="flex items-center gap-2.5 pointer-coarse:min-h-11">
        <input
          ref={box}
          type="checkbox"
          checked={confirmed}
          onChange={(event) => onChange(event.target.checked)}
          aria-invalid={refused || undefined}
          aria-describedby={refused ? errorId : undefined}
          className="size-4 accent-primary"
        />
        {words.ageConfirmed}
      </label>
      {refused && <FieldError id={errorId}>{words.ageUnconfirmed}</FieldError>}
    </div>
  );
}
