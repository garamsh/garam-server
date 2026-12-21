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
}: {
  control: FieldControlProps;
  autoComplete: "current-password" | "new-password";
  words: { showPassword: string; hidePassword: string };
}) {
  const [shown, setShown] = useState(false);
  return (
    <InputGroup className="h-10 pointer-coarse:h-11">
      <InputGroupInput
        {...control}
        name="password"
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
