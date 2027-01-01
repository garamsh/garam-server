"use client";

import { Check } from "lucide-react";
import { useRef, useState, useTransition } from "react";

import { Refusal } from "@garam/design/components/refusal";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@garam/design/ui/alert-dialog";
import { Button } from "@garam/design/ui/button";
import { useTranslator } from "@/lib/messages/locale-context";
import { isUnsent } from "@/lib/unsent-action";

import { useReportOutcome, type OutcomeArea } from "./outcome";
import { usePageAction } from "./page-actions";
import { TypedConfirm } from "./typed-confirm";

/** What every Server Action a dialog sends answers with. */
type ActionState = { status: string; message?: string };

type FormProps<S extends ActionState> = {
  title: string;
  /** What the act costs; the palette's consequence where left out. */
  description?: React.ReactNode;
  /** What the form carries beyond its fields: a diff, a confirmation. */
  children?: (state: S) => React.ReactNode;
  action: (state: S, formData: FormData) => Promise<S>;
  initialState: S;
  /** The hidden values the write is sent with. */
  fields: Record<string, string | number>;
  confirmLabel: string | ((state: S) => string);
  pendingLabel: string;
  destructive?: boolean;
  /**
   * What the person types before an act nothing undoes can be
   * confirmed; `mono` where it is an identifier.
   */
  typed?: { phrase: string; mono?: boolean };
  /** The act cannot be confirmed now; the dialog's text says why. */
  blocked?: boolean;
  /** Whether an answer means the write landed. */
  done: (state: S) => boolean;
  /**
   * The button closing the dialog without writing, where "Cancel" would
   * read as the act itself.
   */
  dismissLabel?: string;
};

/**
 * The console's one confirmation of a write (ADR-0103 §Patterns): a
 * dialog naming the act on its button ("Revoke key", never "Confirm"),
 * which sends the write from its own form and stays open until garam
 * answers. A write that lands closes it; a refusal stays in it, and goes
 * when it closes. Where the caller says what the write did, `outcome`
 * puts it beside the control that opened the dialog. With `command`,
 * the palette lists the act among the page's and opens this dialog.
 */
export function ActionDialog<S extends ActionState>({
  trigger,
  outcome,
  area,
  onAnswer,
  onOpen,
  command,
  returnFocus,
  open: openProp,
  onOpenChange,
  ...form
}: FormProps<S> & {
  /**
   * The control opening the dialog; a `Button`. Left out where the
   * caller opens it through `open`, from a menu or a bulk bar.
   */
  trigger?: React.ReactElement;
  /** Where focus goes on closing, for a dialog with no `trigger`. */
  returnFocus?: React.RefObject<HTMLElement | null>;
  /** Whether the dialog is open, for a caller that opens it itself. */
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  /** What a landed write reports; null where it reports nothing. */
  outcome?: (state: S) => string | null;
  /**
   * Where the page says `outcome`, under an `OutcomeProvider`. Without
   * one, or without an area, it is said beside the control.
   */
  area?: OutcomeArea;
  /** Every answer, for a caller that shows some of them elsewhere. */
  onAnswer?: (state: S) => void;
  /** Each time the dialog opens, for a caller that reads again then. */
  onOpen?: () => void;
  /** How the palette lists the act: its name and what follows from it. */
  command?: { label: string; consequence: string };
}) {
  const [ownOpen, setOwnOpen] = useState(false);
  const open = openProp ?? ownOpen;
  const setOpen = onOpenChange ?? setOwnOpen;
  // Whether a field holds what the person wrote, and whether the dialog
  // is asking before throwing it away: Escape and Cancel ask first.
  const written = useRef(false);
  const [asking, setAsking] = useState(false);
  const openDialog = (next: boolean) => {
    if (!next && written.current) {
      setAsking(true);
      return;
    }
    written.current = false;
    setAsking(false);
    setOpen(next);
    if (next) onOpen?.();
  };
  const discard = () => {
    written.current = false;
    setAsking(false);
    setOpen(false);
  };
  usePageAction(command, () => openDialog(true));
  const [said, setSaid] = useState<string | null>(null);
  const report = useReportOutcome();
  const answered = (next: S) => {
    onAnswer?.(next);
    const landed = form.done(next);
    if (landed) {
      written.current = false;
      setOpen(false);
    }
    const text = landed ? (outcome?.(next) ?? null) : null;
    if (area !== undefined && report !== null) {
      if (text !== null) report(area, text);
    } else {
      setSaid(text);
    }
  };

  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 empty:hidden">
      <AlertDialog open={open} onOpenChange={openDialog}>
        {trigger && <AlertDialogTrigger asChild>{trigger}</AlertDialogTrigger>}
        <AlertDialogContent
          className="sm:max-w-lg"
          onEscapeKeyDown={(event) => {
            // Escape that ends an IME composition is not a request to close.
            if (event.isComposing) event.preventDefault();
          }}
          onOpenAutoFocus={(event) => {
            // The first field takes focus, not Cancel; a dialog with no
            // field leaves it on Cancel, the safe answer.
            const field = (
              event.currentTarget as HTMLElement
            ).querySelector<HTMLElement>(FIRST_FIELD);
            if (field === null) return;
            event.preventDefault();
            field.focus();
          }}
          onCloseAutoFocus={(event) => {
            if (!returnFocus?.current) return;
            event.preventDefault();
            returnFocus.current.focus();
          }}
        >
          <ConfirmForm
            {...form}
            description={
              form.description ?? (command && <p>{command.consequence}</p>)
            }
            onAnswer={answered}
            onWrite={() => {
              written.current = true;
            }}
            asking={asking}
            onKeep={() => setAsking(false)}
            onDiscard={discard}
          />
        </AlertDialogContent>
      </AlertDialog>
      {said !== null && (
        <span
          role="status"
          className="flex items-center gap-1.5 text-muted-foreground"
        >
          <Check aria-hidden className="size-4 shrink-0 text-ok" />
          {said}
        </span>
      )}
    </div>
  );
}

// React resets a form once its action ends, which would untick the boxes of
// a write that was refused and is to be sent again. It hands out no event
// of its own while it does so.
function keepWritten(form: HTMLFormElement | null) {
  form?.addEventListener("reset", stay);
}
const stay = (event: Event) => event.preventDefault();

/** A field the person writes in, which takes focus as the dialog opens. */
const FIRST_FIELD =
  'input:not([type="hidden"]):not([disabled]), textarea:not([disabled]), select:not([disabled])';

/**
 * The dialog's form. It is mounted only while the dialog is open, so
 * what it holds — a refusal, a typed phrase — goes when it closes.
 */
function ConfirmForm<S extends ActionState>({
  title,
  description,
  children,
  action,
  initialState,
  fields,
  confirmLabel,
  pendingLabel,
  destructive = false,
  typed,
  blocked = false,
  done,
  dismissLabel,
  onAnswer,
  onWrite,
  asking,
  onKeep,
  onDiscard,
}: FormProps<S> & {
  onAnswer: (state: S) => void;
  /** A field changed: closing now throws away what was written. */
  onWrite: () => void;
  /** Whether the dialog is asking before it throws the writing away. */
  asking: boolean;
  onKeep: () => void;
  onDiscard: () => void;
}) {
  const t = useTranslator();
  const [state, setState] = useState<S>(initialState);
  const [matched, setMatched] = useState(typed === undefined);
  const [pending, startTransition] = useTransition();
  // A call garam's answer never came back from: said here rather than
  // thrown to a boundary, which would close the dialog as if cancelled
  // (#1631).
  const [unsent, setUnsent] = useState(false);
  const formAction = (formData: FormData) =>
    startTransition(async () => {
      setUnsent(false);
      let next: S;
      try {
        next = await action(state, formData);
      } catch (error) {
        if (!isUnsent(error)) throw error;
        startTransition(() => setUnsent(true));
        return;
      }
      // State set after an await is its own transition (React 19).
      startTransition(() => {
        setState(next);
        onAnswer(next);
      });
    });
  const label =
    typeof confirmLabel === "function" ? confirmLabel(state) : confirmLabel;
  const refused =
    !done(state) && state.status === "error" && state.message !== undefined;

  return (
    <form
      action={formAction}
      className="flex min-w-0 flex-col gap-4"
      ref={keepWritten}
      onInput={(event) => {
        // The phrase typed to confirm is not writing worth keeping.
        if (!(event.target as HTMLElement).closest("[data-typed-confirm]"))
          onWrite();
      }}
      onKeyDown={(event) => {
        // Ctrl+Enter (Cmd+Enter on a Mac) sends the form from any field.
        if (event.nativeEvent.isComposing) return;
        if (event.key !== "Enter" || !(event.ctrlKey || event.metaKey)) return;
        event.preventDefault();
        if (!(blocked || !matched || pending))
          event.currentTarget.requestSubmit();
      }}
    >
      {Object.entries(fields).map(([name, value]) => (
        <input key={name} type="hidden" name={name} value={value} />
      ))}
      <AlertDialogHeader>
        <AlertDialogTitle>{title}</AlertDialogTitle>
        <AlertDialogDescription asChild>
          <div className="flex flex-col gap-2">{description}</div>
        </AlertDialogDescription>
      </AlertDialogHeader>
      {children?.(state)}
      {typed !== undefined && !blocked && (
        <TypedConfirm {...typed} onMatch={setMatched} />
      )}
      {unsent ? (
        <Refusal>{t("shared.unsent")}</Refusal>
      ) : (
        refused && <Refusal>{state.message}</Refusal>
      )}
      {asking ? (
        <div
          role="alert"
          className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-end"
        >
          <p className="text-sm sm:mr-auto">{t("shared.discardAsk")}</p>
          <Button type="button" variant="outline" onClick={onKeep}>
            {t("shared.keepWriting")}
          </Button>
          <Button type="button" variant="destructive" onClick={onDiscard}>
            {t("shared.discard")}
          </Button>
        </div>
      ) : (
        <AlertDialogFooter>
          <AlertDialogCancel disabled={pending}>
            {dismissLabel ?? t("shared.cancel")}
          </AlertDialogCancel>
          <Button
            type="submit"
            variant={destructive ? "destructive" : "default"}
            disabled={blocked || !matched || pending}
          >
            {pending ? pendingLabel : label}
          </Button>
        </AlertDialogFooter>
      )}
    </form>
  );
}
