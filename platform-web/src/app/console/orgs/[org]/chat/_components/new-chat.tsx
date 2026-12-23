"use client";

import { NewChatForm } from "@garam/design/chat/new-chat-form.tsx";
import { Button } from "@garam/design/ui/button";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
} from "@garam/design/ui/dialog";
import { XIcon } from "lucide-react";
import { useRouter } from "next/navigation";
import { useRef } from "react";

import type { ChatCandidate } from "../../../../_components/chat-names";
import { ChatMark } from "../../../../_components/chat-rows";
import { chatHref } from "../../../../_components/navigation";
import { useTranslator } from "@/lib/messages/locale-context";

/**
 * The dialog a chat is started from, a sheet at the foot of a phone: the
 * bots found by name or place, one of them chosen. Leaving it goes back
 * to the chat.
 */
export function NewChat({
  org,
  candidates,
  back,
}: {
  org: string;
  /** The bots a chat can be started with. */
  candidates: readonly ChatCandidate[];
  /** The page under the dialog, where leaving it goes. */
  back: string;
}) {
  const t = useTranslator();
  const router = useRouter();
  const input = useRef<HTMLInputElement>(null);
  const opener = useRef<HTMLElement>(null);
  // Replaced, so that going back does not open the dialog again.
  const close = () => router.replace(back);
  return (
    <Dialog open onOpenChange={(open) => !open && close()}>
      <DialogContent
        showCloseButton={false}
        // The dialog has no trigger of its own to give the focus back
        // to: what opened it is whatever holds the focus as it opens,
        // which `autoFocus` on the field would take first.
        onOpenAutoFocus={(event) => {
          opener.current = document.activeElement as HTMLElement | null;
          // With nobody to search there is no field, and the dialog
          // focuses its own first button.
          if (!input.current) return;
          event.preventDefault();
          input.current.focus();
        }}
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          // Opened from the phone's drawer, the opener left with it: the
          // button that opens the drawer takes the focus instead.
          const from = opener.current;
          if (from?.isConnected && from !== document.body) from.focus();
          else {
            document
              .querySelector<HTMLElement>("[data-sidebar-trigger]")
              ?.focus();
          }
        }}
        className="gap-0 rounded-2xl p-0 max-md:top-auto max-md:bottom-0 max-md:left-0 max-md:max-w-full max-md:translate-x-0 max-md:translate-y-0 max-md:rounded-b-none sm:max-w-120"
        // An Escape that cancels an input method's composition is the
        // input method's.
        onEscapeKeyDown={(event) => {
          if (event.isComposing || event.keyCode === 229) {
            event.preventDefault();
          }
        }}
      >
        <DialogClose asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t("chat.close")}
            className="absolute top-2 right-2 max-md:size-11"
          >
            <XIcon aria-hidden />
          </Button>
        </DialogClose>
        <NewChatForm
          bots={candidates.map(({ grn, name, where }) => ({
            id: grn,
            name,
            detail: where,
          }))}
          words={{
            title: t("chat.new"),
            to: t("chat.to"),
            search: t("chat.nameBot"),
            unpick: (name) => t("chat.unpick", { name }),
            noMatch: t("chat.noMatch"),
            list: t("chat.newTo"),
            cancel: t("chat.cancel"),
            start: t("chat.start"),
          }}
          nobody={t("chat.nobody")}
          mark={({ id, name }) => <ChatMark grn={id} name={name} size={22} />}
          searchRef={input}
          start={(grn) => router.replace(chatHref(org, grn))}
          cancel={close}
        />
        <DialogDescription className="sr-only">
          {t("chat.newAbout")}
        </DialogDescription>
      </DialogContent>
    </Dialog>
  );
}
