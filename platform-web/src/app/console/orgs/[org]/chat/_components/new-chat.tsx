"use client";

import { Button } from "@garam/design/ui/button";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@garam/design/ui/dialog";
import { Input } from "@garam/design/ui/input";
import { SearchIcon, XIcon } from "lucide-react";
import { useRouter } from "next/navigation";
import { useRef, useState } from "react";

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
  const [query, setQuery] = useState("");
  const [picked, setPicked] = useState<string>();
  const found = candidates.filter((one) =>
    `${one.name} ${one.where ?? ""}`
      .toLowerCase()
      .includes(query.trim().toLowerCase()),
  );
  // One the search hides is not chosen, so Enter starts nothing unseen.
  const chosen = found.find((one) => one.grn === picked);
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
        <form
          onSubmit={(event) => {
            event.preventDefault();
            if (chosen) router.replace(chatHref(org, chosen.grn));
          }}
          className="flex min-w-0 flex-col"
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
          <DialogTitle className="pt-4 pr-12 pl-5 text-lg font-name">
            {t("chat.new")}
          </DialogTitle>
          <div className="flex min-w-0 flex-col gap-3.5 px-5 pt-3.5 pb-1">
            {candidates.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t("chat.nobody")}
              </p>
            ) : (
              <>
                <label className="flex flex-col gap-1.5 text-xs font-medium">
                  {t("chat.to")}
                  <span className="relative">
                    <SearchIcon
                      aria-hidden
                      className="pointer-events-none absolute top-1/2 left-2.5 size-3.75 -translate-y-1/2 text-muted-foreground"
                    />
                    <Input
                      ref={input}
                      placeholder={t("chat.nameBot")}
                      className="h-9 pl-8 font-normal max-md:h-11"
                      value={query}
                      onChange={(event) => setQuery(event.target.value)}
                    />
                  </span>
                </label>
                {chosen && (
                  <button
                    type="button"
                    onClick={() => setPicked(undefined)}
                    aria-label={t("chat.unpick", { name: chosen.name })}
                    className="flex h-7 max-w-full items-center gap-1.5 self-start rounded-full border px-2.5 text-xs max-md:h-11"
                  >
                    <span className="truncate">{chosen.name}</span>
                    <XIcon aria-hidden className="size-3 shrink-0" />
                  </button>
                )}
                {found.length === 0 && (
                  <p className="px-2 py-1.5 text-sm text-muted-foreground">
                    {t("chat.noMatch")}
                  </p>
                )}
                <fieldset className="max-h-72 min-w-0 overflow-y-auto rounded-lg border p-1">
                  <legend className="sr-only">{t("chat.newTo")}</legend>
                  {found.map((one) => (
                    <label
                      key={one.grn}
                      className="flex h-10 cursor-pointer items-center gap-2.5 rounded-sm px-2 text-sm hover:bg-muted max-md:h-11"
                    >
                      <input
                        type="radio"
                        name="chat-with"
                        checked={one.grn === picked}
                        onChange={() => setPicked(one.grn)}
                        className="size-4 shrink-0 accent-primary"
                      />
                      <ChatMark grn={one.grn} name={one.name} size={22} />
                      <span className="min-w-0 flex-1 truncate">
                        {one.name}
                      </span>
                      {one.where && (
                        <span className="max-w-40 shrink-0 truncate text-xs text-muted-foreground">
                          {one.where}
                        </span>
                      )}
                    </label>
                  ))}
                </fieldset>
              </>
            )}
          </div>
          <div className="flex justify-end gap-2 px-5 pt-3.5 pb-4.5">
            <Button type="button" variant="outline" onClick={close}>
              {t("chat.cancel")}
            </Button>
            <Button type="submit" disabled={!chosen}>
              {t("chat.start")}
            </Button>
          </div>
        </form>
        <DialogDescription className="sr-only">
          {t("chat.newAbout")}
        </DialogDescription>
      </DialogContent>
    </Dialog>
  );
}
