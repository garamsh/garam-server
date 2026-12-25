import { describe, expect, it, vi } from "vitest";

import { logRoutesOfFailedProxies, routeOf } from "../proxy-log";

const TEMPLATES = [
  "/v1/orgs",
  "/v1/orgs/{org}",
  "/v1/orgs/{org}/bots/{bot}",
  "/v1/orgs/{org}/bots/catalogue",
  "/v1/links/{link}",
];

describe("routeOf", () => {
  it.each([
    ["/v1/orgs", "/v1/orgs"],
    ["/v1/orgs/marked", "/v1/orgs/{org}"],
    ["/v1/orgs/marked/bots/marked", "/v1/orgs/{org}/bots/{bot}"],
    ["/v1/orgs/marked/bots/catalogue", "/v1/orgs/{org}/bots/catalogue"],
    ["/v1/links/marked/marked", "/v1/links/…"],
    ["/v1/links/", "/v1/links/{link}"],
    ["/v1/links//marked", "/v1/links/…"],
    ["/v1/marked", "/v1/…"],
    ["/marked", "/…"],
    ["", "/…"],
  ])("names %s as %s", (path, route) => {
    expect(routeOf(path, TEMPLATES)).toBe(route);
  });
});

describe("logRoutesOfFailedProxies", () => {
  function logging(backend: string) {
    const written = vi.fn();
    const log = { error: written };
    logRoutesOfFailedProxies(backend, TEMPLATES, log);
    return { log, written };
  }

  it("writes the route and what failed, and nothing the caller sent", () => {
    const { log, written } = logging("http://api:8080");
    const refused = Object.assign(new Error("connect marked"), {
      code: "ECONNREFUSED",
    });

    log.error(
      "Failed to proxy http://api:8080/v1/links/marked?q=marked",
      refused,
    );
    log.error("Failed to proxy marked", new TypeError("marked"));
    log.error("Failed to proxy http://api:8080/v1/links/marked", "marked");

    expect(written.mock.calls).toEqual([
      ["Failed to proxy /api/v1/links/{link}: ECONNREFUSED"],
      ["Failed to proxy /api/…: TypeError"],
      ["Failed to proxy /api/v1/links/{link}: unknown"],
    ]);
  });

  it("takes the path the backend is served under off", () => {
    const { log, written } = logging("http://api:8080/garam/");

    log.error("Failed to proxy http://api:8080/garam/v1/orgs/marked", null);

    expect(written).toHaveBeenCalledWith(
      "Failed to proxy /api/v1/orgs/{org}: unknown",
    );
  });

  it("leaves every other line as it is", () => {
    const { log, written } = logging("http://api:8080");
    const error = new Error("a failure");

    log.error("a read failed:", error);
    log.error(error);

    expect(written.mock.calls).toEqual([["a read failed:", error], [error]]);
  });
});
