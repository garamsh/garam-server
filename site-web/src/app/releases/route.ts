import { listReleases } from "@/features/releases";

/**
 * The release list: `{ releases: [...] }`, newest first, with each
 * file's address and checksum. 503 when the release storage cannot
 * be read, so a script does not take an empty list for "no release".
 */
export async function GET() {
  const listing = await listReleases();
  if (listing.state !== "ready") {
    return Response.json(
      { error: "release_storage_unavailable" },
      { status: 503 },
    );
  }
  return Response.json({
    releases: listing.releases.map((release) => ({
      ...release,
      files: release.files.map((file) => ({
        ...file,
        url: `${listing.baseUrl}/${release.version}/${file.name}`,
        signatureUrl: file.signature
          ? `${listing.baseUrl}/${release.version}/${file.signature}`
          : null,
      })),
    })),
  });
}
