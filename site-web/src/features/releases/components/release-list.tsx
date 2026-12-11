import { Badge } from "@garam/design/ui/badge";

import type { ReleaseListing } from "../api/list-releases";

const KIND_LABEL = { deb: "Debian / Ubuntu", rpm: "Fedora", arch: "Arch" };

function size(bytes: number) {
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

/** Every release with its packages, checksums and signatures. */
export function ReleaseList({ listing }: { listing: ReleaseListing }) {
  if (listing.state !== "ready") {
    return (
      <p role="status" className="text-muted-foreground">
        {listing.state === "unconfigured"
          ? "No release is published yet."
          : "The releases cannot be listed right now. Try again shortly."}
      </p>
    );
  }
  if (listing.releases.length === 0) {
    return (
      <p role="status" className="text-muted-foreground">
        No release is published yet.
      </p>
    );
  }
  return (
    <div className="flex flex-col gap-8">
      {listing.releases.map((release) => (
        <section
          key={release.version}
          aria-labelledby={`release-${release.version}`}
          className="flex flex-col gap-3"
        >
          <div className="flex items-center gap-2">
            <h2
              id={`release-${release.version}`}
              className="text-lg font-semibold"
            >
              {release.version}
            </h2>
            {release.prerelease ? (
              <Badge variant="secondary">Pre-release</Badge>
            ) : null}
            <time
              dateTime={release.date}
              className="ml-auto text-sm text-muted-foreground"
            >
              {release.date.slice(0, 10)}
            </time>
          </div>
          <ul className="divide-y divide-border/60 rounded-lg border border-border/60">
            {release.files.map((file) => {
              const href = `${listing.baseUrl}/${release.version}/${file.name}`;
              return (
                <li
                  key={file.name}
                  className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3"
                >
                  <a href={href} className="font-mono text-sm underline">
                    {file.name}
                  </a>
                  <span className="text-sm text-muted-foreground">
                    {KIND_LABEL[file.kind]} · {size(file.size)}
                  </span>
                  {file.signature ? (
                    <a
                      href={`${listing.baseUrl}/${release.version}/${file.signature}`}
                      className="text-sm underline"
                    >
                      Signature
                    </a>
                  ) : null}
                  <code className="w-full truncate text-xs text-muted-foreground">
                    sha256 {file.sha256}
                  </code>
                </li>
              );
            })}
          </ul>
        </section>
      ))}
    </div>
  );
}
