"use client";

import Link from "next/link";
import { useRef, useState } from "react";

import { Button } from "@garam/design/ui/button";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@garam/design/ui/dialog";
import type { AccountDeletion } from "@/features/auth";
import {
  deleteAccount,
  type DeleteAccountState,
} from "@/features/auth/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../action-dialog";
import { orgHref } from "../navigation";

const initialState: DeleteAccountState = { status: "idle" };

/** What the dialog says of the account. */
export type Deleting = Pick<
  AccountDeletion,
  "nickname" | "handOver" | "connections" | "appleByHand"
> & {
  /** Whether the person is in an organization. */
  inOrg: boolean;
};

/**
 * The end of the Sign-ins page: deleting the account (garam ADR-0420).
 * The button leads to signing in again, at `signIn`, and the page the
 * person comes back to has the dialog open, which `deleting` is for.
 * The one owner of an organization is shown which, and no way to delete.
 * A `blocked` one offers nothing to press.
 */
export function DeleteAccount({
  signIn,
  deleting,
  shown,
  fields = {},
  blocked = false,
}: {
  signIn: string;
  deleting: Deleting | null;
  /** The account the screen is drawn for, the one the deletion is of. */
  shown: string;
  /** Posted with the deletion, for where a fresh sign-in returns. */
  fields?: Record<string, string>;
  blocked?: boolean;
}) {
  const t = useTranslator();
  const [open, setOpen] = useState(deleting !== null);
  const button = useRef<HTMLAnchorElement>(null);
  const change = (next: boolean) => {
    setOpen(next);
    // A reload after closing it opens no dialog.
    if (next) return;
    const url = new URL(window.location.href);
    url.searchParams.delete("delete");
    window.history.replaceState(null, "", url.pathname + url.search);
  };
  if (blocked) {
    return (
      <div className="flex justify-end border-t py-5">
        <Button variant="ghost" size="sm" disabled>
          {t("console.deletion.button")}
        </Button>
      </div>
    );
  }
  return (
    <div className="flex justify-end border-t py-5">
      <a
        ref={button}
        href={signIn}
        className="text-sm text-danger underline underline-offset-4"
      >
        {/* A route that answers with a redirect to the issuer, so no
            Link: the router would prefetch and follow it itself. */}
        {t("console.deletion.button")}
      </a>
      {deleting !== null &&
        (deleting.handOver.length > 0 ? (
          <HandOverFirst
            nickname={deleting.nickname}
            orgs={deleting.handOver}
            open={open}
            onOpenChange={change}
            returnFocus={button}
          />
        ) : (
          <ActionDialog
            open={open}
            onOpenChange={change}
            returnFocus={button}
            title={t("console.deletion.button")}
            description={
              <>
                <p className="font-medium text-foreground wrap-anywhere">
                  {t("console.deletion.account", { name: deleting.nickname })}
                </p>
                <p>{t("console.deletion.line")}</p>
                <p>{t("console.deletion.keep")}</p>
                {deleting.connections > 0 && (
                  <p>
                    {t(
                      deleting.connections === 1
                        ? "console.deletion.service"
                        : "console.deletion.services",
                      { n: deleting.connections },
                    )}
                  </p>
                )}
                {deleting.appleByHand && <p>{t("console.deletion.apple")}</p>}
                <p>{t("console.deletion.stays")}</p>
                {deleting.inOrg && <p>{t("console.deletion.pages")}</p>}
                <p>{t("console.deletion.pc")}</p>
              </>
            }
            action={deleteAccount}
            initialState={initialState}
            fields={{ ...fields, shown }}
            confirmLabel={t("console.deletion.button")}
            pendingLabel={t("console.deletion.pending")}
            destructive
            done={() => false}
          />
        ))}
    </div>
  );
}

/** The organizations to hand over or delete first, and where. */
function HandOverFirst({
  nickname,
  orgs,
  open,
  onOpenChange,
  returnFocus,
}: {
  nickname: string;
  orgs: AccountDeletion["handOver"];
  open: boolean;
  onOpenChange: (open: boolean) => void;
  returnFocus: React.RefObject<HTMLElement | null>;
}) {
  const t = useTranslator();
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="sm:max-w-lg"
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          returnFocus.current?.focus();
        }}
      >
        <DialogHeader>
          <DialogTitle>{t("console.deletion.button")}</DialogTitle>
          <DialogDescription asChild>
            <div className="flex flex-col gap-2">
              <p className="font-medium text-foreground wrap-anywhere">
                {t("console.deletion.account", { name: nickname })}
              </p>
              <p>{t("console.deletion.first")}</p>
            </div>
          </DialogDescription>
        </DialogHeader>
        <ul className="flex flex-col divide-y">
          {orgs.map((org) => (
            <li
              key={org.slug}
              className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 py-3"
            >
              <span className="min-w-0 font-medium wrap-anywhere">
                {org.name}
              </span>
              <span className="flex gap-2">
                <Button asChild variant="outline" size="sm">
                  <Link
                    href={orgHref(org.slug, "members")}
                    aria-label={t("console.deletion.handOverOrg", {
                      org: org.name,
                    })}
                  >
                    {t("console.deletion.handOver")}
                  </Link>
                </Button>
                <Button asChild variant="outline" size="sm">
                  <Link
                    href={orgHref(org.slug, "settings")}
                    aria-label={t("console.deletion.deleteOrgNamed", {
                      org: org.name,
                    })}
                  >
                    {t("console.deletion.deleteOrg")}
                  </Link>
                </Button>
              </span>
            </li>
          ))}
        </ul>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">{t("shared.cancel")}</Button>
          </DialogClose>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
