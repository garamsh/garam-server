import { mayApplySkills } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { RefusedRead } from "../../../_components/refused-read";
import { ScreenPage } from "../../../_components/screen-page";
import { SettingsScreen } from "../../../_components/settings/screen";
import { ConsoleSkills } from "../../../_components/skills/settings";

/**
 * The organization's skills, for who may apply them: anyone else who
 * opens the address is told so, as on its other settings.
 */
export async function SkillsScreen({
  org,
  open,
}: {
  org: string;
  open?: string;
}) {
  if (await mayApplySkills(org)) {
    return (
      <SettingsScreen>
        <ConsoleSkills org={org} open={open} />
      </SettingsScreen>
    );
  }
  const t = translator(await readLocale());
  return (
    <ScreenPage title={t("skills.title")}>
      <RefusedRead subject={t("skills.subject")} />
    </ScreenPage>
  );
}
