import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";

import { GET } from "@/app/reads/iam-rules/route";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

const link = {
  role: "member",
  scope: "organization",
  principal: "grn:acme/iam/user/sam",
  resource: "grn:acme/iam/org/acme",
};

function detail(id: string, body: object) {
  return {
    policy: {
      id,
      name: id,
      kind: (body as { kind: string }).kind,
      status: "active",
      defaultVersion: 1,
    },
    versions: [{ version: 1, body, createdBy: "platform" }],
  };
}

const ask = (query: string, headers?: HeadersInit) =>
  GET(new Request(`http://web.test/reads/iam-rules?${query}`, { headers }));

describe("the read of role links", () => {
  it("answers the links among the rules asked for, and leaves the rest out", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/iam-policies/:id`, ({ params }) =>
        params.id === "a"
          ? HttpResponse.json(
              detail("a", { kind: "role-link", roleLink: link }),
            )
          : params.id === "b"
            ? HttpResponse.json(detail("b", { kind: "permit", text: "x" }))
            : new HttpResponse(null, { status: 500 }),
      ),
    );

    const response = await ask("org=acme&ids=a,b,c");

    expect(response.status).toBe(200);
    expect(await response.json()).toEqual({ links: { a: link } });
    expect(response.headers.get("cache-control")).toBe("no-store, private");
  });

  it("refuses a request another site made and one that names too much", async () => {
    const elsewhere = await ask("org=acme&ids=a", {
      "sec-fetch-site": "cross-site",
    });
    expect(elsewhere.status).toBe(403);
    const many = Array.from({ length: 21 }, (_, i) => `p${i}`).join(",");
    expect((await ask(`org=acme&ids=${many}`)).status).toBe(400);
    expect((await ask("org=acme&ids=../x")).status).toBe(400);
    expect((await ask("ids=a")).status).toBe(400);
  });
});
