import { http, HttpResponse } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

const answers = vi.hoisted(() => ({ refused: new Set<string>() }));

const lookup = (name: string) => async () =>
  answers.refused.has(name)
    ? { status: "forbidden" }
    : { status: "ok", data: [] };

vi.mock("../orgs", () => ({
  lookupAgents: lookup("agents"),
  lookupGroups: lookup("teams"),
  lookupOperators: lookup("operators"),
  lookupOrgMembers: lookup("members"),
  lookupProjects: lookup("projects"),
}));
vi.mock("../apps", () => ({
  lookupApps: lookup("apps"),
  lookupInstallations: lookup("installations"),
  lookupInstances: lookup("instances"),
}));
vi.mock("../chat", () => ({ lookupChatBots: lookup("cluster") }));
vi.mock("../registered-bots", () => ({
  lookupRegisteredBots: lookup("registered"),
}));

const { readPolicyNames } = await import("../policy-names");

const names = () =>
  readPolicyNames("acme", {
    grn: "grn:root/iam/org/acme",
    name: "Acme",
  } as Parameters<typeof readPolicyNames>[1]);

describe("the lists a rule is written from", () => {
  beforeEach(() => {
    answers.refused.clear();
    server.use(
      http.get(`${API_URL}/v1/registry`, () =>
        HttpResponse.json({ services: [] }),
      ),
    );
  });

  it("leaves none unread where all are answered", async () => {
    expect((await names()).unread).toEqual([]);
  });

  it("offers the parts of a divided action and not its old name", async () => {
    const action = (name: string) => ({ name, principals: [], resources: [] });
    server.use(
      http.get(`${API_URL}/v1/registry`, () =>
        HttpResponse.json({
          services: [
            {
              name: "iam",
              types: [],
              actions: ["iam:org.update", "iam:org.edit"].map(action),
            },
          ],
        }),
      ),
    );

    const found = await names();

    expect(found.actions).toEqual(["iam:org.edit"]);
    expect(found.catalogue.map((one) => one.name)).toEqual(["iam:org.edit"]);
  });

  it("names each list that was not answered, so none passes for empty", async () => {
    for (const one of ["members", "registered", "installations"])
      answers.refused.add(one);
    server.use(http.get(`${API_URL}/v1/registry`, () => HttpResponse.error()));

    expect((await names()).unread).toEqual([
      "members",
      "bots",
      "installations",
      "clusters",
      "catalogue",
    ]);
  });
});
