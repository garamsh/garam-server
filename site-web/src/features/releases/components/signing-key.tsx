import type { Locale } from "@/lib/locale";

const ISSUE_URL = "https://github.com/garamsh/mvmd/issues/952";

/** `ABCD…` in groups of four, so the digits are read against a terminal. */
function grouped(fingerprint: string) {
  return (
    fingerprint.replace(/\s+/gu, "").toUpperCase().match(/.{4}/gu)?.join(" ") ??
    fingerprint
  );
}

/** One package format's check: the commands to run and the answer that
 *  means the package is genuine. */
type PackageCheck = {
  format: string;
  commands: string;
  good: Record<Locale, string>;
};

const GPG_GOOD = {
  en: "gpg prints Good signature, and the fingerprint it prints equals the one above.",
  ko: "gpg가 Good signature를 출력하고, 출력되는 지문이 위 지문과 같아야 합니다.",
};

/** The three formats a release publishes, each checked the way its own
 *  signature lands in the file (ADR-0322): the .deb carries an armored
 *  `_gpgorigin` member, the .rpm a signature in its header, and the
 *  Arch package a detached `.sig` beside it. The globs match the names
 *  `make package` builds, e.g. `garam_0.1.0_amd64.deb`. */
const PACKAGE_CHECKS: PackageCheck[] = [
  {
    format: "Debian / Ubuntu (.deb)",
    commands: [
      "ar x garam_*.deb _gpgorigin debian-binary control.tar.gz data.tar.gz",
      "cat debian-binary control.tar.gz data.tar.gz | gpg --verify _gpgorigin -",
    ].join("\n"),
    good: GPG_GOOD,
  },
  {
    format: "Fedora / RHEL (.rpm)",
    commands: ["sudo rpm --import signing-key.asc", "rpm -K garam-*.rpm"].join(
      "\n",
    ),
    good: {
      en: "rpm prints digests signatures OK.",
      ko: "rpm이 digests signatures OK를 출력합니다.",
    },
  },
  {
    format: "Arch Linux (.pkg.tar.zst)",
    commands: [
      "gpg --import signing-key.asc",
      "gpg --verify garam-*.pkg.tar.zst.sig garam-*.pkg.tar.zst",
    ].join("\n"),
    good: GPG_GOOD,
  },
];

const WORDS = {
  en: {
    title: "Signing key",
    unpublished: "The fingerprint is not published yet. It is tracked in",
    checkDownload:
      "Check a download against its sha256 above, then against the signature:",
    mustEqual: (command: React.ReactNode) => (
      <>
        The fingerprint {command} prints must equal the one above. If it does
        not, do not install.
      </>
    ),
    checkPackage: "Check a package",
    arch: "Install on Arch Linux",
    archLead:
      "pacman checks the package's signature itself, so add the key to its keyring first:",
    rhel: "Install on Rocky and Alma Linux",
    rhelLead: (enable: React.ReactNode, install: React.ReactNode) => (
      <>
        The RHEL 10 family needs EPEL and CRB for the app&apos;s WebKitGTK
        library: {enable}, then {install}.
      </>
    ),
  },
  ko: {
    title: "서명 키",
    unpublished: "지문은 아직 공개되지 않았습니다. 진행 상황:",
    checkDownload:
      "내려받은 파일을 위의 sha256과 맞춰 본 뒤, 서명으로 확인하세요.",
    mustEqual: (command: React.ReactNode) => (
      <>
        {command}가 출력하는 지문이 위 지문과 같아야 합니다. 다르면 설치하지
        마세요.
      </>
    ),
    checkPackage: "패키지 확인",
    arch: "Arch Linux에 설치",
    archLead:
      "pacman이 패키지 서명을 직접 확인하므로, 먼저 키를 pacman 키링에 넣으세요.",
    rhel: "Rocky, Alma Linux에 설치",
    rhelLead: (enable: React.ReactNode, install: React.ReactNode) => (
      <>
        RHEL 10 계열은 앱의 WebKitGTK 때문에 EPEL과 CRB가 필요합니다. {enable}
        다음 {install}.
      </>
    ),
  },
} satisfies Record<Locale, unknown>;

const PRE =
  "overflow-x-auto rounded-lg border border-border/60 bg-muted/40 p-4 font-mono text-sm leading-[1.375rem]";
const LEAD = "text-base text-pretty text-muted-foreground break-keep";

/** The package signing key's fingerprint and how to check a download. */
export function SigningKey({
  fingerprint,
  keyUrl,
  locale,
}: {
  fingerprint?: string;
  keyUrl: string;
  locale: Locale;
}) {
  const words = WORDS[locale];
  return (
    <section aria-labelledby="signing-key" className="flex flex-col gap-4">
      <h2 id="signing-key" className="text-xl font-semibold">
        {words.title}
      </h2>
      {fingerprint ? (
        <p className="font-mono text-sm break-all">{grouped(fingerprint)}</p>
      ) : (
        <p className="text-muted-foreground">
          {words.unpublished}{" "}
          <a href={ISSUE_URL} className="underline underline-offset-4">
            garamsh/mvmd#952
          </a>
        </p>
      )}
      <p className={LEAD}>{words.checkDownload}</p>
      <pre className={PRE}>
        {`curl -fsSLO ${keyUrl}
gpg --show-keys --fingerprint signing-key.asc
sha256sum -c <(echo "<sha256>  <file>")`}
      </pre>
      <p className={LEAD}>
        {words.mustEqual(
          <code className="font-mono text-sm">gpg --show-keys</code>,
        )}
      </p>
      <h3 className="mt-6 text-lg font-semibold">{words.checkPackage}</h3>
      <div className="flex flex-col gap-6">
        {PACKAGE_CHECKS.map((check) => (
          <div key={check.format} className="flex flex-col gap-2">
            <h4 className="text-sm font-semibold text-foreground">
              {check.format}
            </h4>
            <pre className={PRE}>{check.commands}</pre>
            <p className={LEAD}>{check.good[locale]}</p>
          </div>
        ))}
      </div>
      <h3 className="mt-6 text-lg font-semibold">{words.arch}</h3>
      <p className={LEAD}>{words.archLead}</p>
      <pre className={PRE}>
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
      <h3 className="mt-6 text-lg font-semibold">{words.rhel}</h3>
      <p className={LEAD}>
        {words.rhelLead(
          <code className="font-mono text-sm">
            sudo dnf install epel-release &amp;&amp; sudo dnf config-manager
            --set-enabled crb
          </code>,
          <code className="font-mono text-sm">
            sudo dnf install ./garam-*.rpm
          </code>,
        )}
      </p>
    </section>
  );
}
