import { describe, expect, it } from "vitest";

import { translator } from "@/lib/messages";

import { fromLabel } from "../order-from";

const members = {
  status: "ok" as const,
  data: [
    {
      userGrn: "grn:root/iam/user/ada",
      nickname: "Ada",
      role: "member" as const,
      since: "2026-01-01T00:00:00Z",
    },
  ],
};

describe("fromLabel", () => {
  it("names a member, and calls anybody else the orderer and not one who left", () => {
    const from = (who: string) =>
      fromLabel(translator("en"), "me", who, members);

    expect(from("grn:root/iam/user/ada")).toBe("Ada (person)");
    expect(from("grn:root/iam/user/usr-1")).toBe("Orderer (person)");
  });
});
