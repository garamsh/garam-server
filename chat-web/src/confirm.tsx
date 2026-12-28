// Asks before this browser is signed out, to be approved anew or
// because the person leaves with words that would be lost. The
// dialog is the browser's own: one that adds a style to the page is
// refused by its policy.

import { useEffect, useRef } from "react";

import { Button } from "@garam/design/ui/button";

import { BUTTON, OUTLINE } from "./card";
import { Kept } from "./copy";
import type { Words } from "./words";

export function Confirm({
  words,
  kind,
  others,
  unsent,
  onCancel,
  onConfirm,
}: {
  words: Words;
  kind: "again" | "out";
  /** The person has more computers than the one that released it. */
  others: boolean;
  /** The words that were not sent, which signing out loses. */
  unsent: { id: string; text: string }[];
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => dialog.current?.showModal(), []);
  return (
    <dialog
      ref={dialog}
      aria-labelledby="confirm-title"
      onClose={onCancel}
      className="m-auto w-[min(360px,calc(100vw-2rem))] rounded-[18px] border bg-background p-6 break-keep text-foreground backdrop:bg-black/50"
    >
      <h2 id="confirm-title" className="text-[18px] font-title">
        {kind === "again" ? words.againTitle : words.signOutTitle}
      </h2>
      {kind === "again" && (
        <p className="mt-2 text-muted-foreground">
          {words.again}
          {others && ` ${words.againOthers}`}
        </p>
      )}
      {unsent.length > 0 && (
        <>
          <p className="mt-3">{words.unsentLost}</p>
          <ul className="mt-2 flex max-h-60 flex-col gap-2 overflow-y-auto">
            {unsent.map((one) => (
              <Kept key={one.id} words={words} text={one.text} short />
            ))}
          </ul>
        </>
      )}
      <div className="mt-5 flex justify-end gap-2">
        <Button
          variant="outline"
          className={`${OUTLINE} h-11`}
          onClick={onCancel}
        >
          {words.cancel}
        </Button>
        <Button className={`${BUTTON} h-11`} onClick={onConfirm}>
          {kind === "again" ? words.reconnect : words.signOut}
        </Button>
      </div>
    </dialog>
  );
}
