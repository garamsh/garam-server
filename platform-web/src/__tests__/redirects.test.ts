import { match } from "next/dist/compiled/path-to-regexp";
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

describe("old console addresses", () => {
  it("send Places, and the Operators and Hosts it replaced, to Clusters", async () => {
    expect(await redirectOf("/console/orgs/acme/places")).toBe(
      "/console/orgs/acme/clusters",
    );
    expect(await redirectOf("/console/orgs/acme/places/field-one")).toBe(
      "/console/orgs/acme/clusters/field-one",
    );
    expect(await redirectOf("/console/orgs/acme/places/field-one/keys")).toBe(
      "/console/orgs/acme/clusters/field-one/keys",
    );
    expect(await redirectOf("/console/orgs/acme/operators/field-one")).toBe(
      "/console/orgs/acme/clusters/field-one",
    );
    expect(await redirectOf("/console/orgs/acme/hosts")).toBe(
      "/console/orgs/acme/clusters",
    );
  });

  it("send a person's old page under Members to People, and leave the members list alone", async () => {
    expect(await redirectOf("/console/orgs/acme/members/alice")).toBe(
      "/console/orgs/acme/people/alice",
    );
    expect(await redirectOf("/console/orgs/acme/members")).toBeNull();
  });

  it("leave Clusters, Settings and the rest where they are", async () => {
    expect(await redirectOf("/console/orgs/acme/clusters")).toBeNull();
    expect(await redirectOf("/console/orgs/acme/settings")).toBeNull();
    expect(await redirectOf("/console/orgs/acme/teams")).toBeNull();
  });

  it("are not permanent, so a later address is not remembered for good", async () => {
    const redirects = (await nextConfig.redirects?.()) as Redirect[];
    expect(redirects.every((redirect) => !redirect.permanent)).toBe(true);
  });
});
