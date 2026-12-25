import { describe, expect, it } from "vitest";

import { personNames } from "@/features/orgs/person-name";
import { translator } from "@/lib/messages";

const member = (id: string, nickname?: string) => ({
  userGrn: `grn:root/iam/user/${id}`,
  role: "member" as const,
  since: "2026-01-01T00:00:00Z",
  ...(nickname === undefined ? {} : { nickname }),
});

describe("personNames", () => {
  const read = {
    status: "ok" as const,
    data: [member("ada", "Ada"), member("nameless")],
  };

  it("names a member, and says who is not one has left", () => {
    const nameOf = personNames(translator("en"), read);

    expect(nameOf("grn:root/iam/user/ada")).toBe("Ada");
    expect(nameOf("grn:root/iam/user/nameless")).toBe("No name on record");
    expect(nameOf("grn:root/iam/user/usr-1")).toBe("Former member");
    expect(personNames(translator("ko"), read)("grn:root/iam/user/usr-1")).toBe(
      "나간 사람",
    );
  });

  it("says nobody has left where the members were not read", () => {
    for (const status of ["forbidden", "unreachable"] as const) {
      expect(
        personNames(translator("en"), { status })("grn:root/iam/user/ada"),
      ).toBe("Name not available");
    }
  });

  it("keeps the identifier of what is not a person", () => {
    expect(personNames(translator("en"), read)("grn:acme/iam/bot/reg-1")).toBe(
      "reg-1",
    );
  });
});
