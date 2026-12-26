import { describe, expect, it } from "vitest";

import { fromElsewhere } from "@/lib/request-origin";

const asked = (headers: Record<string, string>) =>
  new Request("http://console.test/files", {
    method: "POST",
    headers: { host: "console.test", ...headers },
  });

describe("fromElsewhere", () => {
  it.each([
    ["same-origin", { "sec-fetch-site": "same-origin" }, false],
    ["typed by the person", { "sec-fetch-site": "none" }, false],
    ["same-site", { "sec-fetch-site": "same-site" }, true],
    ["cross-site", { "sec-fetch-site": "cross-site" }, true],
    ["its own Origin", { origin: "http://console.test" }, false],
    ["another Origin", { origin: "http://other.test" }, true],
    ["an opaque Origin", { origin: "null" }, true],
    ["neither header", {}, false],
  ])("judges %s", (_name, headers, elsewhere) => {
    expect(fromElsewhere(asked(headers as Record<string, string>))).toBe(
      elsewhere,
    );
  });
});
