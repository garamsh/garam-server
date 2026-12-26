import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import CoworkLayout from "@/app/console/orgs/[org]/cowork/layout";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

const BASE = `${API_URL}/v1/orgs/acme/cowork`;

/** What the layout reports to the list column. */
async function reported() {
  const drawn = await CoworkLayout({
    children: null,
    params: Promise.resolve({ org: "acme" }),
  });
  const [report] = (drawn.props as { children: unknown[] }).children;
  return (report as { props: { folders: boolean } }).props;
}

describe("the Cowork layout", () => {
  it.each([true, undefined])(
    "offers folders only where the tree says %s",
    async (folders) => {
      answerCowork([coworkPage({ id: "p-plan", title: "Plan" })]);
      server.use(
        http.get(`${BASE}/page-tree`, () =>
          HttpResponse.json({ pages: [], folders }),
        ),
      );

      expect((await reported()).folders).toBe(folders === true);
    },
  );

  it("reads the tree without files and tasks", async () => {
    answerCowork([]);
    let asked = "";
    server.use(
      http.get(`${BASE}/page-tree`, ({ request }) => {
        asked = new URL(request.url).search;
        return HttpResponse.json({ pages: [] });
      }),
    );

    await reported();

    expect(asked).toBe("?withoutFiles=true&withoutTasks=true");
  });
});
