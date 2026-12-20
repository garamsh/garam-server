"use client";

import { useTranslator } from "@/lib/messages/locale-context";

import type { SettingsSection } from "./settings-page";

/** The links to a settings page's sections, beside them on a wide screen. */
export function SectionsNav({
  title,
  sections,
}: {
  title: string;
  sections: readonly SettingsSection[];
}) {
  const t = useTranslator();
  return (
    <nav
      aria-label={t("settings.sectionsOf", { title })}
      className="hidden md:block"
    >
      <ul className="sticky top-16 flex flex-col gap-0.5">
        {sections.map((section) => (
          <li key={section.id}>
            <a
              href={`#${section.id}`}
              className="block rounded-md px-2 py-1.5 text-muted-foreground outline-none hover:bg-accent hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50"
            >
              {section.title}
            </a>
          </li>
        ))}
      </ul>
    </nav>
  );
}
