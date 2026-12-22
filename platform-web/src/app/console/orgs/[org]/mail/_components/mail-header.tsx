/**
 * What a mail says and when; under that who sent it and of which
 * organization. The organization's name gives way first where the screen
 * is narrow. It says no reason: every item here is the organization's
 * mail.
 */
export function MailHeader({
  mail,
  time,
}: {
  mail: { subject: string; senderName: string; orgName: string };
  time: React.ReactNode;
}) {
  return (
    <header className="flex flex-col gap-1">
      <div className="flex items-baseline justify-between gap-3">
        <h2 className="min-w-0 text-lg font-semibold break-words">
          {mail.subject}
        </h2>
        <span className="shrink-0 text-xs text-muted-foreground">{time}</span>
      </div>
      <p className="flex items-center gap-2 text-sm text-muted-foreground">
        <span className="max-w-[45%] shrink-0 truncate text-foreground">
          {mail.senderName}
        </span>
        <span className="flex min-w-0 items-center gap-1">
          <span
            aria-hidden
            className="flex size-4 shrink-0 items-center justify-center rounded bg-muted text-xs font-semibold"
          >
            {[...mail.orgName][0]}
          </span>
          <span className="truncate">{mail.orgName}</span>
        </span>
      </p>
    </header>
  );
}
