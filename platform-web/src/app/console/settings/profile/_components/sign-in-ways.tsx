"use client";

import { useState } from "react";

import { SettingsButton } from "@garam/design/settings/frame.tsx";
import {
  PROFILE_BUTTON,
  ProfileBlock,
  ProfileLine,
} from "@garam/design/settings/profile-parts.tsx";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@garam/design/ui/dialog";
import type { SignInKind, SignInWay } from "@/features/auth";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { useDay } from "../../../_components/use-day";
import { WayIcon } from "../../../_components/way-icon";
import { wayName } from "../../../_components/way-name";
import { ChangePasswordForm } from "./change-password-form";

/** The ways a person can add, in the order they are offered. */
const ADDABLE: SignInKind[] = ["google", "apple", "email"];

/**
 * How the person signs in (garam ADR-0462). A way is proven on the host
 * one signs in on, so connecting and disconnecting open the site's page,
 * at `methods`, on that way.
 */
export function SignInWays({
  ways,
  providers,
  methods,
  hasPassword,
}: {
  ways: SignInWay[];
  providers: string[];
  methods: string;
  hasPassword: boolean;
}) {
  const t = useTranslator();
  const more = ADDABLE.filter(
    (kind) =>
      providers.includes(kind) && !ways.some((way) => way.kind === kind),
  );
  return (
    <ProfileBlock id="sign-in-methods" title={t("shell.ways.title")}>
      {ways.map((way) => (
        <ProfileLine
          key={way.kind}
          mark={<WayIcon kind={way.kind} />}
          name={t(
            way.kind === "email" && hasPassword
              ? "console.ways.emailPassword"
              : (wayName(way.kind) ?? "shell.ways.other"),
          )}
          detail={<AddedOn at={way.addedAt} />}
        >
          {hasPassword && (way.kind === "email" || way.kind === "username") && (
            <ChangePassword />
          )}
          {/* The last way stays. */}
          {ways.length > 1 && (
            <SettingsButton className={PROFILE_BUTTON} asChild>
              <a href={`${methods}?remove=${way.kind}`}>
                {t("console.ways.disconnect")}
              </a>
            </SettingsButton>
          )}
        </ProfileLine>
      ))}
      {more.map((kind) => (
        <ProfileLine
          key={kind}
          mark={<WayIcon kind={kind} />}
          name={t(wayName(kind) ?? "shell.ways.other")}
        >
          <SettingsButton className={PROFILE_BUTTON} asChild>
            <a href={`${methods}?add=${kind}`}>{t("console.ways.connect")}</a>
          </SettingsButton>
        </ProfileLine>
      ))}
    </ProfileBlock>
  );
}

function AddedOn({ at }: { at: string }) {
  const t = useTranslator();
  const date = useDay(at, useLocale());
  return t("console.ways.addedOn", { date });
}

function ChangePassword() {
  const t = useTranslator();
  const [open, setOpen] = useState(false);
  return (
    <>
      <SettingsButton
        type="button"
        className={PROFILE_BUTTON}
        onClick={() => setOpen(true)}
      >
        {t("console.password.title")}
      </SettingsButton>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle>{t("console.password.title")}</DialogTitle>
          </DialogHeader>
          <ChangePasswordForm />
        </DialogContent>
      </Dialog>
    </>
  );
}
