"use client";

import { Button } from "@garam/design/ui/button";

import { useTranslator } from "@/lib/messages/locale-context";

/**
 * Saves the policy. With a list still empty it can be pressed, and the
 * press calls the empty lists out in place of sending anything.
 */
export function SaveButton({
  pending,
  savable,
  missing,
  callOut,
}: {
  pending: boolean;
  savable: boolean;
  missing: boolean;
  callOut: () => void;
}) {
  const t = useTranslator();
  return (
    <Button
      type="submit"
      disabled={pending || !(savable || missing)}
      onClick={(event) => {
        if (savable) return;
        event.preventDefault();
        callOut();
      }}
    >
      {t(
        pending
          ? "permissions.newVersion.storing"
          : "permissions.newVersion.store",
      )}
    </Button>
  );
}
