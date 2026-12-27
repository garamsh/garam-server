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
    expect(apple().status).toBe(404);
    expect(android().status).toBe(404);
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
    const [statement] = await android().json();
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
