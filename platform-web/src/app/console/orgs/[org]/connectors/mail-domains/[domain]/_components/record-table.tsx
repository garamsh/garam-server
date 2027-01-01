import { StatusDot, type StatusTone } from "@/components/status-dot";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@garam/design/ui/table";
import type { EmailRecord } from "@/features/orgs";
import type { MessageKey, Translate } from "@/lib/messages";

import { CopyableCode } from "../../../clusters/_components/copyable-code";

/** What records are for, as the page says it; a later one has no words. */
type Purpose = "proof" | "receiving" | "sending" | "other";

// Signing and the two records of sending are one thing to a reader:
// what lets mail from bots arrive.
function purposeOf({ purpose }: EmailRecord): Purpose {
  switch (purpose) {
    case "proof":
    case "receiving":
      return purpose;
    case "signing":
    case "sending":
      return "sending";
    default:
      return "other";
  }
}

function foundOf({ found }: EmailRecord): {
  tone: StatusTone;
  word: MessageKey;
} {
  switch (found) {
    case "right":
      return { tone: "ok", word: "mailDomains.found.right" };
    case "wrong":
      return { tone: "danger", word: "mailDomains.found.wrong" };
    case "absent":
      return { tone: "neutral", word: "mailDomains.found.absent" };
    default:
      return { tone: "neutral", word: "mailDomains.found.unchecked" };
  }
}

/**
 * The records to write in a domain's DNS, by what each is for, with
 * what garam found of it. Which there are and what they hold is the
 * server's to say.
 */
export function RecordTable({
  t,
  label,
  org,
  records,
}: {
  t: Translate;
  label: string;
  /** The organization's name, for the record that proves it. */
  org: string;
  records: readonly EmailRecord[];
}) {
  const groups = Map.groupBy(records, purposeOf);
  return (
    <Table aria-label={label}>
      <TableHeader>
        <TableRow>
          <TableHead>{t("mailDomains.column.type")}</TableHead>
          <TableHead>{t("mailDomains.column.name")}</TableHead>
          <TableHead>{t("mailDomains.column.value")}</TableHead>
          <TableHead>{t("mailDomains.column.status")}</TableHead>
        </TableRow>
      </TableHeader>
      {[...groups].map(([purpose, rows]) => (
        <TableBody key={purpose}>
          {purpose !== "other" && (
            <TableRow>
              <TableHead
                scope="rowgroup"
                colSpan={4}
                className="whitespace-normal text-muted-foreground"
              >
                {t(`mailDomains.for.${purpose}`, { org })}
              </TableHead>
            </TableRow>
          )}
          {rows.map((record) => (
            <RecordRow
              key={`${record.type} ${record.name} ${record.value}`}
              t={t}
              record={record}
            />
          ))}
        </TableBody>
      ))}
    </Table>
  );
}

function RecordRow({ t, record }: { t: Translate; record: EmailRecord }) {
  const { type, name, value, priority, found, seen = [] } = record;
  const { tone, word } = foundOf(record);
  return (
    <TableRow>
      <TableCell className="align-top">{type}</TableCell>
      <TableCell className="min-w-40 align-top whitespace-normal">
        <CopyableCode
          value={name}
          shown={name}
          label={t("mailDomains.nameOf", { name })}
        />
      </TableCell>
      <TableCell className="min-w-56 align-top whitespace-normal">
        <CopyableCode
          value={value}
          shown={value}
          label={t("mailDomains.valueOf", { name })}
        />
        {priority !== undefined && (
          <p className="text-muted-foreground">
            {t("mailDomains.priority", { priority })}
          </p>
        )}
        {found === "wrong" && (
          <p className="mt-1 wrap-anywhere">
            {seen.length === 0
              ? t("mailDomains.unseen")
              : t("mailDomains.seen", { seen: seen.join(", ") })}
          </p>
        )}
      </TableCell>
      <TableCell className="align-top">
        <StatusDot tone={tone} label={t(word)} />
      </TableCell>
    </TableRow>
  );
}
