"use client";

import { useSyncExternalStore } from "react";

import { toMarkdown } from "@garam/design/cowork/editor/markdown.ts";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogTitle,
} from "@garam/design/ui/alert-dialog";
import { Button } from "@garam/design/ui/button";

import { useTranslator } from "@/lib/messages/locale-context";

import {
  endSession,
  readParting,
  signOut,
  stay,
  watchParting,
} from "./sign-out";

/**
 * Asks before signing out gives up what Cowork could not save. Writing
 * of a page that can no longer take it is shown to be copied, and given
 * up one at a time.
 */
export function SignOutAsking() {
  const t = useTranslator();
  const parting = useSyncExternalStore(watchParting, readParting, () => null);
  if (!parting) return null;
  return (
    <AlertDialog open onOpenChange={(open) => !open && stay()}>
      <AlertDialogContent>
        <AlertDialogTitle>{t("shell.unsaved.title")}</AlertDialogTitle>
        <AlertDialogDescription>
          {t("shell.unsaved.signOutAbout")}
        </AlertDialogDescription>
        {parting.written.map((one) => {
          const text = [one.title, toMarkdown(one.blocks, () => "")]
            .filter(Boolean)
            .join("\n\n");
          return (
            <div key={one.key} className="flex flex-col gap-2">
              <pre className="max-h-40 overflow-auto rounded bg-muted p-2 text-xs whitespace-pre-wrap">
                {text}
              </pre>
              <div className="flex justify-end gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => void navigator.clipboard.writeText(text)}
                >
                  {t("shell.unsaved.copy")}
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    one.discard();
                    stay();
                    void signOut();
                  }}
                >
                  {t("shell.unsaved.discard")}
                </Button>
              </div>
            </div>
          );
        })}
        <div className="flex justify-end gap-2">
          <AlertDialogCancel>{t("shell.unsaved.stay")}</AlertDialogCancel>
          <Button variant="destructive" onClick={endSession}>
            {t("shell.unsaved.signOut")}
          </Button>
        </div>
      </AlertDialogContent>
    </AlertDialog>
  );
}
