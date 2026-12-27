/** A field's label, control and what is said under it, on the card. */
export const FIELD =
  "gap-1.5 data-[invalid=true]:text-foreground [&_[data-slot=field-description]]:text-xs [&_[data-slot=field-description]]:leading-[18px] [&_[data-slot=field-error]]:text-xs [&_[data-slot=field-error]]:leading-[18px]";

/** A field's control: the card's 40px, 44px under a finger. */
export const CONTROL = "h-10 px-3 dark:bg-transparent pointer-coarse:h-11";

/** The card's filled button, and its outlined one. */
export const ACTION = "h-10 w-full bg-clip-border pointer-coarse:h-11";
export const OUTLINE_ACTION = `${ACTION} border-border dark:border-border dark:bg-transparent`;
/** A link drawn as a button, under the code field. */
export const TEXT_ACTION =
  "h-auto px-0 font-normal text-foreground underline pointer-coarse:h-11";

/** Moves the focus to the field `name` of `form`, where it is shown. */
export function focusField(form: HTMLFormElement | null, name: string) {
  form?.querySelector<HTMLInputElement>(`input[name="${name}"]`)?.focus();
}
