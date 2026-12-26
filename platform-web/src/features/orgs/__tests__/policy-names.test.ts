import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { readPolicyNames } from "@/features/orgs/api/policy-names";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

const ORG = `${API_URL}/v1/orgs/acme`;
const organization = {
  grn: "grn:acme/iam/org/acme",
  name: "Acme",
} as Parameters<typeof readPolicyNames>[1];

const bot = (id: string) => `grn:acme/iam/bot/${id}`;
const owner = { grn: "grn:root/iam/user/alice", name: "Alice" };

describe("the names the policy editor offers", () => {
  it("holds the bots of every place and the connectors by app", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    server.use(
      http.get(`${ORG}/members`, () => HttpResponse.json([])),
      http.get(`${ORG}/groups`, () => HttpResponse.json({ groups: [] })),
      http.get(`${ORG}/projects`, () => HttpResponse.json({ projects: [] })),
      http.get(`${ORG}/operators`, () => problem(403, "forbidden", "no")),
      http.get(`${API_URL}/v1/registry`, () =>
        HttpResponse.json({ services: [] }),
      ),
      http.get(`${ORG}/bots`, () => HttpResponse.json({ bots: [] })),
      http.get(`${ORG}/registered-bots`, () =>
        HttpResponse.json({
          bots: [
            {
              grn: bot("laptop"),
              name: "Laptop",
              state: "active",
              owner,
              createdAt: "2026-12-01T00:00:00Z",
            },
          ],
        }),
      ),
      http.get(`${ORG}/chat/bots`, () =>
        HttpResponse.json({
          bots: [
            {
              grn: bot("cluster"),
              name: "Cluster",
              namespace: "bots",
              instance: "grn:acme/iam/instance/one",
              instanceName: "One",
            },
          ],
        }),
      ),
      http.get(`${ORG}/installations`, () =>
        HttpResponse.json([
          {
            grn: "grn:acme/iam/installation/mailer",
            orgGrn: organization.grn,
            appGrn: "grn:root/iam/app/mailer",
            incarnation: "1",
            projects: [],
            botHosting: false,
            acceptedActions: [],
            createdBy: owner.grn,
            createdAt: "2026-12-01T00:00:00Z",
          },
        ]),
      ),
      http.get(`${ORG}/apps`, () =>
        HttpResponse.json([
          {
            grn: "grn:root/iam/app/mailer",
            slug: "mailer",
            name: "Mailer",
            description: "",
            visibility: "public",
            requestedActions: [],
            requestsBotHosting: false,
            instances: "one",
            delivery: "pull",
          },
        ]),
      ),
      http.get(`${ORG}/installations/mailer/instances`, () =>
        HttpResponse.json([]),
      ),
    );

    const names = await readPolicyNames("acme", organization);

    expect(names.bots.map((one) => one.name).sort()).toEqual([
      "Cluster",
      "Laptop",
    ]);
    expect(names.installations).toEqual([
      { grn: "grn:acme/iam/installation/mailer", name: "Mailer" },
    ]);
  });
});
