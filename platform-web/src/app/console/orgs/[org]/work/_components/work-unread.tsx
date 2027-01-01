import type { Translate } from "@/lib/messages";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { RefusedRead } from "../../../../_components/refused-read";
import type { WorkRead } from "./work-rows";

/** A read of the bots' work that was not had, said and never shown as none. */
export function WorkUnread({
  status,
  subject,
  t,
}: {
  status: Exclude<WorkRead["status"], "ok">;
  subject: string;
  t: Translate;
}) {
  if (status === "forbidden") return <RefusedRead subject={subject} />;
  if (status === "unreachable") return <ApiUnreachable subject={subject} />;
  return <p className="text-muted-foreground">{t("orgBots.work.notMoved")}</p>;
}
