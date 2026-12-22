import { redirectToChosenOrg } from "../_components/chosen-org";

/**
 * `/console/inbox` with no organization named; with one, the proxy
 * draws the organization's page at this address (ADR-0399).
 */
export default async function ChosenOrgInboxPage({
  searchParams,
}: Readonly<{
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}>) {
  await redirectToChosenOrg("mail", await searchParams);
}
