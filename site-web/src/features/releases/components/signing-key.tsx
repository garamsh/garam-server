const ISSUE_URL = "https://github.com/garamsh/mvmd/issues/952";

/** `ABCD…` in groups of four, so the digits are read against a terminal. */
function grouped(fingerprint: string) {
  return (
    fingerprint.replace(/\s+/gu, "").toUpperCase().match(/.{4}/gu)?.join(" ") ??
    fingerprint
  );
}

/** The package signing key's fingerprint and how to check a download. */
export function SigningKey({
  fingerprint,
  keyUrl,
}: {
  fingerprint?: string;
  keyUrl?: string;
}) {
  return (
    <section aria-labelledby="signing-key" className="flex flex-col gap-3">
      <h2 id="signing-key" className="text-lg font-semibold">
        Signing key
      </h2>
      {fingerprint ? (
        <p className="font-mono text-sm break-all">{grouped(fingerprint)}</p>
      ) : (
        <p className="text-muted-foreground">
          The fingerprint is not published yet. It is tracked in{" "}
          <a href={ISSUE_URL} className="underline">
            garamsh/mvmd#952
          </a>
          .
        </p>
      )}
      <p className="text-sm text-muted-foreground">
        Check a download against the checksum above, then against the signature:
      </p>
      <pre className="overflow-x-auto rounded-lg border border-border/60 p-4 font-mono text-xs">
        {`${keyUrl ? `curl -fsSLO ${keyUrl}\n` : ""}gpg --show-keys --fingerprint signing-key.asc
gpg --import signing-key.asc
sha256sum -c <(echo "<sha256>  <file>")
gpg --verify <file>.sig <file>`}
      </pre>
      <p className="text-sm text-muted-foreground">
        The fingerprint <code className="font-mono">gpg --show-keys</code>{" "}
        prints must equal the one above; if it does not, do not install.
      </p>
    </section>
  );
}
