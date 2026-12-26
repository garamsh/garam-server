import type { Metadata } from "next";

import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { SettingsScreen } from "../../_components/settings/screen";
import { LookScreen } from "./_components/look-screen";

export async function generateMetadata(): Promise<Metadata> {
  return {
    title: `${translator(await readLocale())("prefs.look")} — garam`,
  };
}

export default function Page() {
  return (
    <SettingsScreen>
      <LookScreen />
    </SettingsScreen>
  );
}
