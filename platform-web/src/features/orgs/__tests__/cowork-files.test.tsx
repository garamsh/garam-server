import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { createFilePort } from "@/features/orgs/api/cowork-files";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

/** What starting an upload sent, over an address the browser resolves. */
async function started(target: { parent: string }) {
  const sent: unknown[] = [];
  server.use(
    http.post("*/api/v1/orgs/acme/cowork/uploads", async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ id: "u1", size: 1, partSize: 1, parts: 1 });
    }),
  );
  const files = createFilePort("acme", { movePage: async () => {} });
  await files.startUpload({ name: "a.txt", size: 1, target });
  return sent;
}

describe("the console's file port", () => {
  it("names no page over a file that goes to the top", async () => {
    expect(await started({ parent: "" })).toEqual([{ name: "a.txt", size: 1 }]);
  });

  it("names the folder a file goes under", async () => {
    expect(await started({ parent: "p1" })).toEqual([
      { name: "a.txt", size: 1, parent: "p1" },
    ]);
  });
});
