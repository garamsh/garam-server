import { lookupDocumentFolders } from "@/features/orgs";

import { ReportShellFolders } from "../../../_components/shell-folders";

/**
 * Reports the organization's document folders to the list column
 * (mockup 8 ODocs draws them there), for the list and for a document's
 * page alike. A read that was refused or never answered reports none:
 * the page says why, and the column does not guess.
 */
export default async function DocumentsLayout({
  children,
  params,
}: {
  children: React.ReactNode;
  params: Promise<{ org: string }>;
}) {
  const { org } = await params;
  const folders = await lookupDocumentFolders(org);
  return (
    <>
      {folders.status === "ok" && (
        <ReportShellFolders
          org={org}
          folders={folders.data.folders}
          top={folders.data.top}
        />
      )}
      {children}
    </>
  );
}
