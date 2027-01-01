import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import {
  GET,
  HEAD,
} from "@/app/console/orgs/[org]/settings/data/[export]/file/route";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

const PAGE = "/console/orgs/acme/settings/data";
const FILE = `${API_URL}/v1/orgs/acme/exports/e1/file`;

function answered(answer: () => Response) {
  const asked = vi.fn();
  server.use(
    http.get(FILE, () => {
      asked();
      return answer();
    }),
  );
  return asked;
}

const file = () =>
  new HttpResponse("sealed", {
    headers: {
      "content-type": "application/zip",
      "content-length": "6",
      "content-disposition": 'attachment; filename="garam.zip"',
    },
  });

const ask = (from = "same-origin") =>
  GET(
    new Request(`http://console.test${PAGE}/e1/file`, {
      headers: { "sec-fetch-site": from },
    }),
    { params: Promise.resolve({ org: "acme", export: "e1" }) },
  );

describe("the file of the company's data", () => {
  it("is handed over as a download, with its length and its name", async () => {
    answered(file);

    const response = await ask();

    expect(await response.text()).toBe("sealed");
    expect(Object.fromEntries(response.headers)).toEqual({
      "cache-control": "private, no-store",
      "content-disposition": 'attachment; filename="garam.zip"',
      "content-length": "6",
      "content-type": "application/zip",
      "x-content-type-options": "nosniff",
    });
  });

  it("is not asked for by another origin's link, nor by a HEAD", async () => {
    const asked = answered(file);

    expect((await ask("cross-site")).status).toBe(403);
    expect((await ask("same-site")).status).toBe(403);
    expect(HEAD().status).toBe(405);
    expect(asked).not.toHaveBeenCalled();

    await ask("none");
    expect(asked).toHaveBeenCalledOnce();
  });

  it.each([
    [
      "an old sign-in",
      () =>
        problem(403, "permission_denied", "old", { reason: "sign_in_again" }),
    ],
    ["no session", () => problem(401, "unauthenticated", "none")],
  ])("sends %s to sign in and back to the press", async (_, answer) => {
    answered(answer);

    const response = await ask();

    expect(response.status).toBe(303);
    expect(response.headers.get("location")).toBe(
      `/auth/sign-in?${new URLSearchParams({ next: `${PAGE}?resume=e1`, again: "1" })}`,
    );
  });

  it.each([
    [
      "a file that is gone",
      () =>
        problem(409, "failed_precondition", "gone", {
          reason: "org_export_state",
        }),
    ],
    ["another owner", () => problem(403, "permission_denied", "not yours")],
    ["no answer", () => HttpResponse.error()],
  ])("says %s on the page", async (_, answer) => {
    answered(answer);

    const response = await ask();

    expect(response.status).toBe(303);
    expect(response.headers.get("location")).toBe(`${PAGE}?refused=1`);
  });
});
