import { afterEach, describe, expect, it, vi } from "vitest";

afterEach(() => {
  vi.unstubAllEnvs();
  vi.resetModules();
});

const FINGERPRINT = Array.from({ length: 32 }, () => "AB").join(":");

async function routes(teamId: string, fingerprints: string) {
  vi.resetModules();
  vi.stubEnv("GARAM_APPLE_TEAM_ID", teamId);
  vi.stubEnv("GARAM_ANDROID_CERT_SHA256", fingerprints);
  return {
    apple: (await import("../apple-app-site-association/route")).GET,
    android: (await import("../assetlinks.json/route")).GET,
  };
}

describe("the app's association files", () => {
  it("are not there where the deployment names no signer", async () => {
    const { apple, android } = await routes("", "");
    for (const answer of [apple(), android()]) {
      expect(answer.status).toBe(404);
      // A bare 404, not the not-found page: the proxy puts no policy on
      // these paths, so neither may answer HTML.
      expect(answer.headers.get("content-type")).toBeNull();
      expect(await answer.text()).toBe("");
    }
  });

  it("name the app under the deployment's team", async () => {
    const { apple } = await routes("TEAM000000", "");
    const answer = apple();
    expect(answer.headers.get("content-type")).toContain("application/json");
    expect(await answer.json()).toEqual({
      webcredentials: { apps: ["TEAM000000.sh.garam.mobile"] },
    });
  });

  it("name every certificate the app is signed with", async () => {
    const other = FINGERPRINT.replaceAll("AB", "cd");
    const { android } = await routes("", `${FINGERPRINT}, ${other}`);
    const answer = android();
    expect(answer.headers.get("content-type")).toContain("application/json");
    const [statement] = await answer.json();
    expect(statement.target).toEqual({
      namespace: "android_app",
      package_name: "sh.garam.mobile",
      sha256_cert_fingerprints: [FINGERPRINT, other.toUpperCase()],
    });
  });

  it("refuse to start on a value of another shape", async () => {
    await expect(routes("team", "")).rejects.toThrow();
    await expect(routes("", "AB:CD")).rejects.toThrow();
  });
});
