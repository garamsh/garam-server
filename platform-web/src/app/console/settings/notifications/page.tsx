import type { Metadata } from "next";

import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { SettingsScreen } from "../../_components/settings/screen";
import { NotificationsScreen } from "./_components/notifications-screen";

export async function generateMetadata(): Promise<Metadata> {
  return {
    title: `${translator(await readLocale())("prefs.notifications")} — garam`,
  };
}

export default function Page() {
  return (
    <SettingsScreen>
      <NotificationsScreen />
    </SettingsScreen>
  );
}
