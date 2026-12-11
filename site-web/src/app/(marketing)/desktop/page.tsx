import {
  Bot,
  FileText,
  MessagesSquare,
  Plug,
  ShieldCheck,
  Workflow,
} from "lucide-react";
import type { Metadata } from "next";

import { Button } from "@garam/design/ui/button";

import { SectionHeading } from "../_components/section-heading";
import { CommandBlock } from "./_components/command-block";
import { ProcessPath } from "./_components/process-path";

/**
 * Where the package is described, in the repository. Nothing is
 * published yet (docs/architecture/desktop-app.md §Packaging), so the
 * page offers the build from source and this, never a download.
 */
const PACKAGING_NOTES =
  "https://github.com/garamsh/garam/blob/dev/packaging/README.md";

/**
 * What the `garam` package does, each part built in garam-desktop's
 * hub (docs/architecture/desktop-hub.md); claims.test.ts binds every
 * existence claim here to the repository.
 */
const FEATURES = [
  {
    icon: Bot,
    title: "Bots with a SOUL",
    body: "Create a bot from a name and a SOUL, its standing instructions. It keeps its own memory on its own data volume and works one task at a time in a bubblewrap and Landlock sandbox on this PC; the helpers it starts act with its authority and no other.",
  },
  {
    icon: MessagesSquare,
    title: "Chat and mail",
    body: "Chat with a bot and it wakes at once with a task, whose result comes back as its reply; a reply to you is a desktop notification. Mail piles up in an inbox, the bot's or yours, and wakes nobody.",
  },
  {
    icon: ShieldCheck,
    title: "Rules between bots",
    body: "Every message and wake passes one check. A reply, a hand-off along a process path, and a message between a group's lead and its members go through; anything else between bots waits for your grant. A switch turns bot-to-bot talk off, and by default a wake chain stops at 8 deep or 32 wakes.",
  },
  {
    icon: Workflow,
    title: "Products and processes",
    body: "A product has a manager: a person, a bot or a group, which acts through its lead. Its processes chain and branch; an item handed to several of them splits into sub-items, which join again once all are done.",
  },
  {
    icon: Plug,
    title: "Connectors",
    body: "Connect GitHub with one button: you approve a code on GitHub, the token stays in the Secret Service keyring, and the bots you give the connector call GitHub's remote MCP server through the app. Adding an MCP server by hand is an advanced option.",
  },
  {
    icon: FileText,
    title: "Documents and automations",
    body: "Documents in Markdown, HTML or plain text that you and your bots read and write, their HTML kept to an allowlist and shown in a sandboxed frame. An automation sends a bot a chat on a schedule, in your local time.",
  },
];

/** The commands of packaging/README.md §Install, one per distribution. */
const INSTALL = [
  {
    label: "Debian, Ubuntu",
    command: "sudo apt install ./packaging/out/dist/*.deb",
  },
  { label: "Fedora", command: "sudo dnf install ./packaging/out/dist/*.rpm" },
  {
    label: "Arch",
    command: "sudo pacman -U ./packaging/out/dist/*.pkg.tar.zst",
  },
];

/** The commands of packaging/README.md §Uninstall. */
const UNINSTALL = [
  { label: "Debian, Ubuntu", command: "sudo apt remove garam" },
  { label: "Fedora", command: "sudo dnf remove garam" },
  { label: "Arch", command: "sudo pacman -R garam" },
];

export const metadata: Metadata = {
  title: "garam for the Linux desktop",
  description:
    "One package on a Linux PC: bots with their own SOUL and memory, chat and mail, products and processes, beside you.",
};

/** The first release, the `garam` desktop package, and how to install it. */
export default function DesktopPage() {
  return (
    <>
      <section className="relative overflow-hidden border-b border-border/60">
        <div
          aria-hidden
          className="ruled-plane pointer-events-none absolute inset-0"
        />
        <div className="relative mx-auto grid w-full max-w-shell gap-14 px-6 pt-20 pb-section lg:grid-cols-2 lg:items-center lg:gap-16 lg:pt-28">
          <div className="flex flex-col items-start gap-6">
            <span className="inline-flex items-center gap-2 rounded-full border border-border bg-background/60 px-3 py-1 text-xs font-semibold text-muted-foreground">
              <span aria-hidden className="size-1.5 rounded-full bg-brand" />
              garam for the Linux desktop
            </span>
            <h1 className="font-heading text-display font-semibold text-balance">
              Erase the line between bots and people.
            </h1>
            <p className="max-w-xl text-lead text-pretty text-muted-foreground">
              One package on a Linux PC. Bots with their own SOUL and memory
              work beside you in a sandbox on your machine, and you and they
              chat, mail and hand work on to each other the same way. No
              account, no organization.
            </p>
            <div className="flex flex-wrap items-center gap-2 pt-2">
              <Button asChild size="lg">
                <a href="#install">Build and install</a>
              </Button>
              <Button asChild size="lg" variant="outline">
                <a href={PACKAGING_NOTES}>Read the packaging notes</a>
              </Button>
            </div>
            <p className="text-sm text-muted-foreground">
              Nothing is published yet: you build the package from the source.
            </p>
          </div>
          <ProcessPath />
        </div>
      </section>

      <section id="release" className="scroll-mt-20 border-b border-border/60">
        <div className="mx-auto w-full max-w-shell px-6 py-section">
          <SectionHeading
            eyebrow="In the release"
            title="What one PC holds"
            body="The app keeps the records you and your bots share in one database on this PC. People and bots are the same kind of participant: a product, its processes and its items never say which one is a bot."
          />
          <ul className="mt-12 grid border-t border-l border-border sm:grid-cols-2 lg:grid-cols-3">
            {FEATURES.map(({ icon: Icon, title, body }) => (
              <li
                key={title}
                className="flex flex-col gap-3 border-r border-b border-border p-8"
              >
                <Icon aria-hidden className="size-5 text-brand" />
                <h3 className="font-heading text-base font-medium">{title}</h3>
                <p className="text-sm text-pretty text-muted-foreground">
                  {body}
                </p>
              </li>
            ))}
          </ul>
          <p className="mt-6 text-sm text-muted-foreground">
            In this release the only person is you, the PC&rsquo;s user. Your
            bots run Claude Code, so they need a Claude sign-in, which you give
            them from the app.
          </p>
        </div>
      </section>

      <section
        id="install"
        className="scroll-mt-20 border-b border-border/60 bg-muted/30"
      >
        <div className="mx-auto w-full max-w-shell px-6 py-section">
          <SectionHeading
            eyebrow="Install"
            title="Build the package, then install it"
            body="The garam package carries the desktop app, garam's host connector and the garam-bot daemon together, for x86-64 Linux with GTK 4, WebKitGTK 6.0 and libsoup 3."
          />
          <ol className="mt-12 grid gap-px overflow-hidden rounded-xl border border-border bg-border lg:grid-cols-3">
            <li className="flex flex-col gap-4 bg-background p-6">
              <span className="font-mono text-xs text-brand">1</span>
              <h3 className="font-heading text-base font-medium">
                Build it from the source
              </h3>
              <CommandBlock
                label="Every distribution"
                command={
                  "git clone https://github.com/garamsh/garam.git\ncd garam\nmake package"
                }
              />
              <p className="text-sm text-pretty text-muted-foreground">
                <code className="font-mono text-xs">make package</code> writes a
                .deb, an .rpm and an Arch package into{" "}
                <code className="font-mono text-xs">packaging/out/dist/</code>{" "}
                and reads the first two back with dpkg-deb and rpm. It needs Go,
                Node with pnpm, and the GTK 4, WebKitGTK 6.0 and libsoup 3
                development files. On Arch,{" "}
                <code className="font-mono text-xs">make package-arch</code>{" "}
                builds the Arch package alone.
              </p>
            </li>
            <li className="flex flex-col gap-4 bg-background p-6">
              <span className="font-mono text-xs text-brand">2</span>
              <h3 className="font-heading text-base font-medium">Install it</h3>
              {INSTALL.map(({ label, command }) => (
                <CommandBlock key={label} label={label} command={command} />
              ))}
            </li>
            <li className="flex flex-col gap-4 bg-background p-6">
              <span className="font-mono text-xs text-brand">3</span>
              <h3 className="font-heading text-base font-medium">Open garam</h3>
              <p className="text-sm text-pretty text-muted-foreground">
                The install makes the accounts the daemon and the connector run
                as, and enables and starts{" "}
                <code className="font-mono text-xs">
                  garam-bot-daemon.service
                </code>{" "}
                and{" "}
                <code className="font-mono text-xs">
                  garam-connector.service
                </code>
                : a first install needs no systemctl command.
              </p>
              <p className="text-sm text-pretty text-muted-foreground">
                Open garam from your applications menu. Where the daemon does
                not yet admit your account, the app offers to allow it and asks
                for your password once. Then sign your bots in to Claude and
                create your first bot.
              </p>
              <p className="text-sm text-pretty text-muted-foreground">
                The package recommends bubblewrap, which the sandbox a bot works
                in needs.
              </p>
            </li>
          </ol>
        </div>
      </section>

      <section className="mx-auto w-full max-w-shell px-6 py-section">
        <div className="flex flex-col gap-8 rounded-2xl border border-border px-6 py-12 md:flex-row md:items-start md:gap-12 md:px-10">
          <div className="flex max-w-sm flex-col gap-3">
            <h2 className="font-heading text-title font-semibold">Remove it</h2>
            <p className="text-sm text-pretty text-muted-foreground">
              The package replaces the separate{" "}
              <code className="font-mono text-xs">garam-desktop</code>,{" "}
              <code className="font-mono text-xs">garam-connector</code> and{" "}
              <code className="font-mono text-xs">garam-bot-daemon</code>{" "}
              packages where they are installed, and is removed by its one name.
            </p>
          </div>
          <div className="flex flex-1 flex-col gap-4">
            {UNINSTALL.map(({ label, command }) => (
              <CommandBlock key={label} label={label} command={command} />
            ))}
          </div>
        </div>
      </section>
    </>
  );
}
