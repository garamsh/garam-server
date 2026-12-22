"use client";

import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@garam/design/ui/tabs";

import type { Locale } from "@/lib/locale";

import { DISTROS, INSTALL_COMMANDS, type Distro } from "../repository";
import { CopyButton } from "./copy-button";

const DISTRO_LABEL: Record<Distro, string> = {
  debian: "Debian · Ubuntu",
  fedora: "Fedora",
  arch: "Arch",
  rhel: "RHEL 10",
};

const WORDS = {
  en: {
    title: "Install on Linux",
    lead: "Register once and install.",
    system: "Distribution",
    copy: "Copy the command",
    copied: "Copied",
    updates: "After that, updates arrive with your system updates.",
  },
  ko: {
    title: "리눅스에 설치",
    lead: "한 번 등록하고 설치합니다.",
    system: "배포판",
    copy: "명령 복사",
    copied: "복사함",
    updates: "그 뒤로는 시스템 업데이트로 받습니다.",
  },
} satisfies Record<Locale, unknown>;

/**
 * One command that registers the package repository and installs the
 * app, for the system chosen. A long command scrolls inside its own
 * box, so the page never does.
 */
export function InstallCommand({
  distro,
  locale,
}: {
  /** The system chosen before the visitor chooses one. */
  distro: Distro;
  locale: Locale;
}) {
  const words = WORDS[locale];
  return (
    <section aria-labelledby="install" className="flex flex-col gap-4">
      <div className="flex flex-col gap-1">
        <h2 id="install" className="text-xl font-semibold">
          {words.title}
        </h2>
        <p className="text-base text-muted-foreground break-keep">
          {words.lead}
        </p>
      </div>
      <Tabs defaultValue={distro} className="min-w-0 gap-3">
        <TabsList
          aria-label={words.system}
          className="max-w-full max-sm:w-full"
        >
          {DISTROS.map((name) => (
            <TabsTrigger key={name} value={name} className="sm:px-3">
              {DISTRO_LABEL[name]}
            </TabsTrigger>
          ))}
        </TabsList>
        {DISTROS.map((name) => (
          <TabsContent key={name} value={name}>
            <div className="flex items-center gap-2 rounded-lg border border-border/60 bg-muted/40 py-2 pr-2 pl-4">
              <pre
                tabIndex={0}
                className="min-w-0 flex-1 overflow-x-auto py-2 font-mono text-sm leading-[1.375rem]"
              >
                <code>{INSTALL_COMMANDS[name]}</code>
              </pre>
              <CopyButton
                value={INSTALL_COMMANDS[name]}
                label={words.copy}
                copied={words.copied}
              />
            </div>
          </TabsContent>
        ))}
      </Tabs>
      <p className="text-muted-foreground break-keep">{words.updates}</p>
    </section>
  );
}
