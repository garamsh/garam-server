"use client";

import { Eye, EyeOff } from "lucide-react";
import { useState } from "react";

import type { FieldControlProps } from "@garam/design/components/form-field";
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
} from "@garam/design/ui/input-group";

/**
 * A password field with a button that shows what was typed. A password
 * here is long and typed once, so reading it back is how a person
 * catches a slip before submitting.
 */
export function PasswordInput({
  control,
  autoComplete,
  words,
  value,
  onChange,
  onFocus,
  minLength,
}: {
  control: FieldControlProps;
  /** Held by the caller where it keeps what was typed. */
  value?: string;
  onChange?: (value: string) => void;
  onFocus?: () => void;
  minLength?: number;
  autoComplete: "current-password" | "new-password";
  words: { showPassword: string; hidePassword: string };
}) {
  const [shown, setShown] = useState(false);
  return (
    <InputGroup className="h-10 dark:bg-transparent pointer-coarse:h-11">
      <InputGroupInput
        {...control}
        name="password"
        value={value}
        onChange={onChange && ((event) => onChange(event.target.value))}
        onFocus={onFocus}
        minLength={minLength}
        className="px-3"
        type={shown ? "text" : "password"}
        required
        autoComplete={autoComplete}
        autoCapitalize="none"
        spellCheck={false}
      />
      <InputGroupAddon align="inline-end">
        <InputGroupButton
          size="icon-sm"
          aria-label={shown ? words.hidePassword : words.showPassword}
          onClick={() => setShown((value) => !value)}
          className="size-8"
        >
          {shown ? <EyeOff aria-hidden /> : <Eye aria-hidden />}
        </InputGroupButton>
      </InputGroupAddon>
    </InputGroup>
  );
}
