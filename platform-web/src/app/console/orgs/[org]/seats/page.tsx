import type { Metadata } from "next";

import { getOrg } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { SeatScreen } from "./_components/seat-screen";

/** Head metadata for the seats route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("seat.title") };
}

/**
 * The organization's seats for members' bots (garam ADR-0394). The
 * organization is read for itself, so one the caller cannot read
 * answers 404 (ADR-0011).
 */
export default async function SeatsPage({
  params,
  searchParams,
}: {
  params: Promise<{ org: string }>;
  searchParams?: Promise<{ write?: string }>;
}) {
  const { org } = await params;
  // A seat to write to, by address, where a list of bots led here.
  const { write } = (await searchParams) ?? {};
  await getOrg(org);
  return (
    <div className="p-4 md:p-10">
      <SeatScreen org={org} write={write} />
    </div>
  );
}
