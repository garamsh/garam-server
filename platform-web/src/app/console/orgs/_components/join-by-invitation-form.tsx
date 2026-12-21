"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";

import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { Label } from "@garam/design/ui/label";
import { useTranslator } from "@/lib/messages/locale-context";

/**
 * An invitation token's alphabet: the backend renders it as hex
 * (`platform/internal/org/invitation.go`), and this accepts the wider
 * GRN identifier alphabet, lowercase letters, digits and hyphens, so
 * a hex token passes. Holding a token to it keeps anything else out of
 * the path the form builds.
 */
const TOKEN = /^[a-z0-9-]+$/;
const INVITATION_PATH = /^\/console\/invitations\/([a-z0-9-]+)\/?$/;

/**
 * The token an invitation link carries, or null where `value` is not
 * one. A link is what the people page hands out
 * (`<origin>/console/invitations/<token>`); its origin is not checked,
 * since only the token is used and the invitation page asks the backend
 * whether it admits anyone. A bare token, as someone might copy it out
 * of the link, is taken as it is.
 */
export function invitationTokenOf(value: string): string | null {
  const trimmed = value.trim();
  if (TOKEN.test(trimmed)) return trimmed;
  let url: URL;
  try {
    url = new URL(trimmed);
  } catch {
    return null;
  }
  return INVITATION_PATH.exec(url.pathname)?.[1] ?? null;
}

/**
 * Joins an organization from the invitation link someone sent: the link
 * goes to the console's invitation page, which names the organization
 * and role and accepts it. Only the token travels, rebuilt into a path
 * on this console, so a pasted link cannot send the visitor elsewhere.
 */
export function JoinByInvitationForm() {
  const t = useTranslator();
  const router = useRouter();
  const [refusal, setRefusal] = useState<string | null>(null);

  return (
    <form
      className="flex w-full flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        const link = new FormData(event.currentTarget).get("invitation");
        const token = invitationTokenOf(typeof link === "string" ? link : "");
        if (token === null) {
          setRefusal(t("orgs.join.invalid"));
          return;
        }
        setRefusal(null);
        router.push(`/console/invitations/${token}`);
      }}
    >
      <div className="flex flex-col gap-2">
        <Label htmlFor="invitation">{t("orgs.join.link")}</Label>
        <Input
          id="invitation"
          name="invitation"
          required
          autoComplete="off"
          className="h-10 pointer-coarse:h-11"
        />
      </div>
      {refusal !== null && <Refusal>{refusal}</Refusal>}
      <div>
        <Button
          type="submit"
          variant="outline"
          className="h-10 px-4 pointer-coarse:h-11"
        >
          {t("orgs.join.submit")}
        </Button>
      </div>
    </form>
  );
}
