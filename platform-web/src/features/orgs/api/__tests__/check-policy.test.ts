import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";

import { checkPolicy } from "@/features/orgs/actions";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

const CHECK = `${API_URL}/v1/orgs/acme/iam-policies/check`;
const draft = { kind: "permit", text: "permit" } as const;

const answer = (status: number) =>
  server.use(
    http.post(CHECK, () => HttpResponse.json({ code: "x" }, { status })),
  );

describe("checking a policy draft", () => {
  it("tells the minute's bound from a check that could not be made", async () => {
    answer(429);
    expect(await checkPolicy("acme", draft)).toEqual({ status: "busy" });

    answer(503);
    expect(await checkPolicy("acme", draft)).toEqual({ status: "failed" });
  });
});
