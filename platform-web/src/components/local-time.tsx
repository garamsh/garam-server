import { formatTime } from "@/lib/format-time";
import type { Locale } from "@/lib/locale";

/** A moment, in the reader's language and time zone. */
export function LocalTime({
  value,
  locale,
}: {
  value: string;
  locale: Locale;
}) {
  const time = formatTime(value, { locale });
  if (!time) return null;
  return (
    <time
      dateTime={time.iso}
      title={time.absolute}
      suppressHydrationWarning
      className="tabular-nums"
    >
      {time.absolute}
    </time>
  );
}
