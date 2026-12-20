const ISSUE_URL = "https://github.com/garamsh/mvmd/issues/952";

/** `ABCD…` in groups of four, so the digits are read against a terminal. */
function grouped(fingerprint: string) {
  return (
    fingerprint.replace(/\s+/gu, "").toUpperCase().match(/.{4}/gu)?.join(" ") ??
    fingerprint
  );
}

/** One package format's check: the commands to run and the answer that
 *  means the package is genuine, in English and in Korean. */
type PackageCheck = {
  format: string;
  commands: string;
  goodEn: string;
  goodKo: string;
};

/** The three formats a release publishes, each checked the way its own
 *  signature lands in the file (ADR-0322): the .deb carries an armored
 *  `_gpgorigin` member, the .rpm a signature in its header, and the
 *  Arch package a detached `.sig` beside it. The globs match the names
 *  `make package` builds, e.g. `garam_0.1.0_amd64.deb`. */
const PACKAGE_CHECKS: PackageCheck[] = [
  {
    format: "Debian and Ubuntu (.deb)",
    commands: [
      "ar x garam_*.deb _gpgorigin debian-binary control.tar.gz data.tar.gz",
      "cat debian-binary control.tar.gz data.tar.gz | gpg --verify _gpgorigin -",
    ].join("\n"),
    goodEn:
      "gpg prints Good signature, and the fingerprint it prints equals the one above.",
    goodKo:
      "gpg가 Good signature를 출력하고, 출력되는 지문이 위 지문과 같아야 합니다.",
  },
  {
    format: "Fedora and RHEL (.rpm)",
    commands: ["sudo rpm --import signing-key.asc", "rpm -K garam-*.rpm"].join(
      "\n",
    ),
    goodEn: "rpm prints digests signatures OK.",
    goodKo: "rpm이 digests signatures OK를 출력합니다.",
  },
  {
    format: "Arch Linux (.pkg.tar.zst)",
    commands: [
      "gpg --import signing-key.asc",
      "gpg --verify garam-*.pkg.tar.zst.sig garam-*.pkg.tar.zst",
    ].join("\n"),
    goodEn:
      "gpg prints Good signature, and the fingerprint it prints equals the one above.",
    goodKo:
      "gpg가 Good signature를 출력하고, 출력되는 지문이 위 지문과 같아야 합니다.",
  },
];

/** The package signing key's fingerprint and how to check a download. */
export function SigningKey({
  fingerprint,
  keyUrl,
}: {
  fingerprint?: string;
  keyUrl: string;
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
        Check a download against its sha256 in the list above, then against the
        signature:
      </p>
      <pre className="overflow-x-auto rounded-lg border border-border/60 p-4 font-mono text-xs">
        {`curl -fsSLO ${keyUrl}
gpg --show-keys --fingerprint signing-key.asc
sha256sum -c <(echo "<sha256>  <file>")`}
      </pre>
      <p className="text-sm text-muted-foreground">
        The fingerprint <code className="font-mono">gpg --show-keys</code>{" "}
        prints must equal the one above; if it does not, do not install.
      </p>
      <h3 className="text-base font-semibold">Check a package</h3>
      <div className="flex flex-col gap-6">
        {PACKAGE_CHECKS.map((check) => (
          <div key={check.format} className="flex flex-col gap-2">
            <h4 className="text-sm font-medium">{check.format}</h4>
            <pre className="overflow-x-auto rounded-lg border border-border/60 p-4 font-mono text-xs">
              {check.commands}
            </pre>
            {/* The same answer in both languages, each line labelled
                with its own, so neither reads as part of the other. */}
            <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm text-muted-foreground">
              <dt className="font-medium">English</dt>
              <dd>{check.goodEn}</dd>
              <dt lang="ko" className="font-medium">
                한국어
              </dt>
              <dd lang="ko">{check.goodKo}</dd>
            </dl>
          </div>
        ))}
      </div>
      <h3 className="text-base font-semibold">Install on Arch Linux</h3>
      <p className="text-sm text-muted-foreground">
        pacman checks the package&apos;s signature itself, so add the key to its
        keyring first:
      </p>
      <pre className="overflow-x-auto rounded-lg border border-border/60 p-4 font-mono text-xs">
        {[
          "sudo pacman-key --add signing-key.asc",
          `sudo pacman-key --lsign-key ${
            fingerprint
              ? fingerprint.replace(/\s+/gu, "").toUpperCase()
              : "<fingerprint>"
          }`,
          "sudo pacman -U garam-*.pkg.tar.zst",
        ].join("\n")}
      </pre>
      <h3 className="text-base font-semibold">
        Install on Rocky and Alma Linux
      </h3>
      <p className="text-sm text-muted-foreground">
        The RHEL 10 family needs EPEL and CRB for the app&apos;s WebKitGTK
        library:{" "}
        <code className="font-mono">
          sudo dnf install epel-release &amp;&amp; sudo dnf config-manager
          --set-enabled crb
        </code>
        , then <code className="font-mono">sudo dnf install ./garam-*.rpm</code>
        .
      </p>
    </section>
  );
}
