import { Building2, FileStack, FolderTree } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { Button } from "@garam/design/ui/button";

import { PolicyAttachments } from "./_components/policy-attachments";
import { SectionHeading } from "./_components/section-heading";

/**
 * Every claim on this page has to exist in the product: organizations
 * and invitations, groups and projects, and versioned policy documents
 * kept per organization. It names no sign-in provider: which
 * ones a deployment offers is the backend's answer at runtime, and this
 * page is the same for every deployment.
 */
const CAPABILITIES = [
  {
    icon: Building2,
    title: "Invitation, not signup",
    body: "An organization grows by invitation, never by open signup. A single-use, expiring token admits a user with a fixed org role — admin or member, never owner.",
  },
  {
    icon: FolderTree,
    title: "Groups and projects",
    body: "Groups bundle people; a project holds a unit of work. Both live under one organization, carry their own members, and can hold roles scoped to that resource alone.",
  },
  {
    icon: FileStack,
    title: "Policies per organization",
    body: "IAM-style documents, stored per organization and versioned append-only. A role link grants, a guardrail forbids, and a matching forbid anywhere in the set ends the decision.",
  },
];

export const metadata: Metadata = {
  description:
    "One organization for the people and the agents that work in it.",
};

/** The public front door; everything on it is readable signed out. */
export default function LandingPage() {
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
              Identity, organization, authorization
            </span>
            <h1 className="font-heading text-display font-semibold text-balance">
              One organization for the people and the agents that work in it.
            </h1>
            <p className="max-w-xl text-lead text-pretty text-muted-foreground">
              garam holds the identities, the structure they belong to, and the
              policy documents that decide what each may do. A bot has an
              identity of its own and is a subject of the same policies.
            </p>
            <div className="flex flex-wrap items-center gap-2 pt-2">
              {/* A document navigation: `/console` is the console's
                  origin (ADR-0131), which this app redirects to. */}
              <Button asChild size="lg">
                <a href="/console">Open the console</a>
              </Button>
              <Button asChild size="lg" variant="outline">
                <Link href="/login">Sign in</Link>
              </Button>
            </div>
            <p className="text-sm text-muted-foreground">
              Membership is by invitation. Open the link your organization sent
              you to join.
            </p>
          </div>
          <PolicyAttachments />
        </div>
      </section>

      <section className="border-b border-border/60">
        <div className="mx-auto w-full max-w-shell px-6 py-section">
          <SectionHeading
            eyebrow="Organization"
            title="What an organization holds"
            body="The structure people are invited into, and the policy documents that decide what anything in it may reach."
          />
          <ul className="mt-12 grid border-t border-l border-border md:grid-cols-3">
            {CAPABILITIES.map(({ icon: Icon, title, body }) => (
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
        </div>
      </section>

      <section className="mx-auto w-full max-w-shell px-6 py-section">
        <div className="flex flex-col items-center gap-5 rounded-2xl border border-border px-6 py-16 text-center">
          <h2 className="font-heading text-title font-semibold">
            In the console today
          </h2>
          <p className="max-w-xl text-lead text-pretty text-muted-foreground">
            The organizations you belong to, and for each one its teams, people,
            bots, projects, places, permissions, and settings.
          </p>
          <Button asChild size="lg" className="mt-1">
            <a href="/console">Open the console</a>
          </Button>
        </div>
      </section>
    </>
  );
}
