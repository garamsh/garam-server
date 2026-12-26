"use client";

import { useEffect, useState } from "react";

import { NotificationSettings } from "@garam/design/settings/notifications.tsx";
import {
  setNotification,
  type NotificationKind,
  type NotificationsState,
} from "@/features/auth/actions";
import { readNotifications } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

const KINDS = [
  { id: "chats", label: "shell.notifications.chats" },
  { id: "handOffs", label: "shell.notifications.handOffs" },
  { id: "faults", label: "shell.notifications.faults" },
] as const satisfies readonly { id: NotificationKind; label: string }[];

/**
 * The member's notification choices, read from the platform and written
 * back one kind at a time (ADR-0280). What a switch shows is what the
 * platform answered it holds.
 */
export function NotificationsScreen() {
  const t = useTranslator();
  const [state, setState] = useState<NotificationsState | null>(null);
  const [saving, setSaving] = useState(false);
  const [unsaved, setUnsaved] = useState(false);

  useEffect(() => {
    let current = true;
    void readNotifications().then(
      (read) => {
        if (current) setState(read);
      },
      () => {
        if (current) setState({ status: "unavailable" });
      },
    );
    return () => {
      current = false;
    };
  }, []);

  const choose = (id: string, on: boolean) => {
    const kind = KINDS.find((one) => one.id === id)?.id;
    if (!kind) return;
    setSaving(true);
    void setNotification(kind, on).then((saved) => {
      setSaving(false);
      setUnsaved(saved.status !== "ok");
      if (saved.status === "ok") setState(saved);
    });
  };

  return (
    <NotificationSettings
      kinds={KINDS.map(({ id, label }) => ({
        id,
        label: t(label),
        on: state?.status === "ok" ? state.notifications[id] : undefined,
      }))}
      busy={saving}
      choose={choose}
      failure={
        state?.status === "unavailable"
          ? t("shell.notifications.unavailable")
          : unsaved
            ? t("shell.notifications.saveFailed")
            : undefined
      }
    />
  );
}
