import { STATUS_CODES } from "node:http";

import { HttpResponse } from "msw";

/**
 * What the backend answers a refusal with: an RFC 9457 problem served
 * as `application/problem+json`, whose `type` is `about:blank`, `title`
 * the status's reason phrase and `detail` the server's English, with
 * garam's `kind` and, where one applies, `reason`, `path`,
 * `accounts` and `resource` beside them (ADR-0327).
 */
export function problem(
  status: number,
  kind: string,
  detail: string,
  extra?: {
    reason?: string;
    path?: string;
    accounts?: string[];
    resource?: string;
  },
) {
  return HttpResponse.json(
    {
      type: "about:blank",
      title: STATUS_CODES[status] ?? "",
      status,
      detail,
      kind,
      ...extra,
    },
    { status, headers: { "content-type": "application/problem+json" } },
  );
}
