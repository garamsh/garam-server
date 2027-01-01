import { match } from "next/dist/compiled/path-to-regexp";
import { unstable_getResponseFromNextConfig } from "next/experimental/testing/server";
import { describe, expect, it } from "vitest";

import nextConfig from "../../next.config";

type Redirect = { source: string; destination: string; permanent: boolean };

/** Where an old address is sent, by the first redirect that matches it. */
async function redirectOf(pathname: string): Promise<string | null> {
  const redirects = (await nextConfig.redirects?.()) as Redirect[];
  for (const redirect of redirects) {
    const hit = match(redirect.source, { decode: decodeURIComponent })(
      pathname,
    );
    if (!hit) continue;
    const params = hit.params as Record<string, string | string[]>;
    return redirect.destination
      .replace(":org", String(params.org))
      .replace(/\/:path\*$/, () => {
        const rest = params.path;
        return rest ? `/${[rest].flat().join("/")}` : "";
      });
  }
  return null;
}

/** Each old address below an organization, and where it now leads. */
async function expectMoves(moves: [from: string, to: string][]) {
  for (const [from, to] of moves) {
    expect(await redirectOf(`/console/orgs/acme/${from}`), from).toBe(
      `/console/orgs/acme/${to}`,
    );
  }
}

describe("old console addresses", () => {
  it("send each list Connectors replaced to its group", async () => {
    await expectMoves([
      ["clusters", "connectors#bot-clusters"],
      ["places", "connectors#bot-clusters"],
      ["hosts", "connectors#bot-clusters"],
      ["operators", "connectors#bot-clusters"],
      ["connectors/clusters", "connectors#bot-clusters"],
      ["apps", "connectors#services"],
      ["connectors/services", "connectors#services"],
      // garam's consent callback comes back here with its query.
      ["connections", "connectors"],
    ]);
  });

  it("send a detail page to the same place under Connectors", async () => {
    await expectMoves([
      ["clusters/field-one", "connectors/clusters/field-one"],
      ["clusters/field-one/connect", "connectors/clusters/field-one/connect"],
      ["places/field-one/keys", "connectors/clusters/field-one/keys"],
      ["operators/field-one", "connectors/clusters/field-one"],
      ["apps/garam-bot-connector", "connectors/services/garam-bot-connector"],
      [
        "apps/garam-bot-connector/i-1a2b",
        "connectors/services/garam-bot-connector/i-1a2b",
      ],
    ]);
  });

  it("send the connector program's pages to the cluster list", async () => {
    await expectMoves([
      ["connectors/services/garam-bot-connector", "connectors#bot-clusters"],
      [
        "connectors/services/garam-bot-connector/i-1a2b",
        "connectors#bot-clusters",
      ],
    ]);
  });

  it("send a person's old page under Members to People, and leave the members list alone", async () => {
    expect(await redirectOf("/console/orgs/acme/members/alice")).toBe(
      "/console/orgs/acme/people/alice",
    );
    expect(await redirectOf("/console/orgs/acme/members")).toBeNull();
    expect(await redirectOf("/console/orgs/acme/members/add")).toBeNull();
    expect(await redirectOf("/console/orgs/acme/members/alice/access")).toBe(
      "/console/orgs/acme/people/alice/access",
    );
  });

  it("send the screens the settings took over to where they are drawn", async () => {
    await expectMoves([
      ["overview", "products"],
      ["projects", "members?tab=projects"],
    ]);
    // A project keeps its own page.
    expect(await redirectOf("/console/orgs/acme/projects/frontend")).toBeNull();
    expect(await redirectOf("/console/sessions")).toBe("/console/account");
  });

  it("carry the app's account to the account screen", async () => {
    const account = new URLSearchParams({ account: "grn:root/iam/user/ada" });
    const response = await unstable_getResponseFromNextConfig({
      url: `http://console.test/console/sessions?${account}`,
      nextConfig,
    });

    expect(response.headers.get("location")).toBe(
      `http://console.test/console/account?${account}`,
    );
  });

  it("leave Connectors, Settings and the rest where they are", async () => {
    expect(await redirectOf("/console/orgs/acme/connectors")).toBeNull();
    expect(
      await redirectOf("/console/orgs/acme/connectors/clusters/field-one"),
    ).toBeNull();
    expect(await redirectOf("/console/orgs/acme/settings")).toBeNull();
    expect(await redirectOf("/console/orgs/acme/teams")).toBeNull();
  });

  // Asked of Next's own matcher, which is what carries a query over. Its
  // testing helper writes a query after a destination's fragment, unlike
  // the server, so `?connect` is asked of the real server end to end.
  it("keep the query the consent callback comes back with", async () => {
    const response = await unstable_getResponseFromNextConfig({
      url: "http://console.test/console/orgs/acme/connections?connection=tracker&result=connected",
      nextConfig,
    });

    expect(response.headers.get("location")).toBe(
      "http://console.test/console/orgs/acme/connectors?connection=tracker&result=connected",
    );
  });

  it("are not permanent, so a later address is not remembered for good", async () => {
    const redirects = (await nextConfig.redirects?.()) as Redirect[];
    expect(redirects.every((redirect) => !redirect.permanent)).toBe(true);
  });
});
