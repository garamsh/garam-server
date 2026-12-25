import type { components } from "@garam/platform-sdk-ts/api";
import { HttpResponse, http } from "msw";

import { API_URL, answerPermissionChecks } from "./handlers";
import { problem } from "./problem";
import { server } from "../setup";

type CoworkPage = components["schemas"]["CoworkPage"];

/** A page as garam answers one, with `over` for what a test is about. */
export function coworkPage(
  over: Partial<CoworkPage> & { id: string; title: string },
): CoworkPage {
  return {
    position: "a",
    kind: "page",
    properties: {},
    sheet: { properties: [], views: [] },
    access: { role: "manage", own: true },
    author: "grn:root/iam/user/alice",
    editor: "grn:root/iam/user/alice",
    version: 1,
    size: 0,
    createdAt: "2026-01-02T03:04:05Z",
    changedAt: "2026-01-02T03:04:05Z",
    ...over,
  };
}

/** The Cowork reads of one organization over these pages. */
export function answerCowork(pages: CoworkPage[]) {
  const listed = pages.map((page) => ({ ...page, body: undefined }));
  const BASE = `${API_URL}/v1/orgs/acme/cowork`;
  server.use(
    http.get(`${API_URL}/v1/orgs/acme`, () =>
      HttpResponse.json({
        grn: "grn:root/iam/org/acme",
        name: "Acme",
        createdAt: "2026-12-01T00:00:00Z",
      }),
    ),
    http.get(`${BASE}/page-tree`, () => HttpResponse.json({ pages: listed })),
    http.get(`${BASE}/pinned-pages`, () =>
      HttpResponse.json({ pages: listed.filter((p) => p.id === "p-plan") }),
    ),
    http.get(`${BASE}/agenda/:kind`, () => HttpResponse.json({ entries: [] })),
    http.get(`${BASE}/pages`, ({ request }) => {
      const query = new URL(request.url).searchParams;
      // The latest first is the server's to order; the mock keeps the
      // order given and leaves out what the server leaves out.
      if (query.has("recent")) {
        return HttpResponse.json({ pages: listed.filter((p) => !p.reserved) });
      }
      const parent = query.get("parent");
      return HttpResponse.json({
        pages: listed.filter((p) => (p.parent ?? null) === parent),
      });
    }),
    http.get(`${BASE}/pages/:id`, ({ params }) => {
      const found = pages.find((p) => p.id === params.id);
      return found ? HttpResponse.json(found) : problem(404, "not_found", "no");
    }),
    http.get(`${BASE}/pages/:id/backlinks`, () =>
      HttpResponse.json({ pages: [] }),
    ),
    http.get(`${BASE}/nodes/:id/sharing`, () =>
      HttpResponse.json({ shares: [], recipients: [], listedOnly: false }),
    ),
    http.get(`${BASE}/nodes/:id/comments`, () =>
      HttpResponse.json({
        comments: [],
        threads: [],
        version: 1,
        revision: 0,
      }),
    ),
    answerPermissionChecks(() => "allow"),
  );
}
