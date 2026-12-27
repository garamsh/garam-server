import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";

import { server } from "@/testing/setup";
import { LocaleProvider } from "@/lib/messages/locale-context";

import { ManagedRuleGroup } from "../_components/managed-rules";
import { ruleSentence } from "../_components/rule-sentence";
import { translator } from "@/lib/messages";

const SAM = "grn:acme/iam/user/sam";
const ORG = "grn:acme/iam/org/acme";
const TEAM = "grn:acme/iam/group/design";
const PROJECT = "grn:acme/iam/project/web";
const NAMES = { [SAM]: "Sam", [TEAM]: "Design", [PROJECT]: "Web" };

describe("a role link said as a sentence", () => {
  const say = (
    principal: string,
    resource: string,
    scope: "organization" | "team-or-project" = "organization",
  ) =>
    ruleSentence(
      translator("ko"),
      { role: "admin", scope, principal, resource },
      NAMES,
    );

  it("says who holds which role over what", () => {
    expect(say(SAM, ORG)).toBe("Sam은 조직의 관리자입니다");
    expect(say(TEAM, ORG)).toBe("Design 팀은 조직의 관리자입니다");
    expect(say(TEAM, PROJECT, "team-or-project")).toBe(
      "Design 팀은 Web 프로젝트의 관리자입니다",
    );
    expect(say(TEAM, TEAM, "team-or-project")).toBe(
      "Design 팀에는 팀 안의 관리자 역할이 있습니다",
    );
  });

  it("says nothing of a name it does not know or a shape it does not expect", () => {
    expect(say("grn:acme/iam/user/gone", ORG)).toBeNull();
    expect(
      say(TEAM, "grn:acme/iam/project/gone", "team-or-project"),
    ).toBeNull();
    expect(say(SAM, PROJECT)).toBeNull();
    expect(say(SAM, SAM, "team-or-project")).toBeNull();
  });
});

describe("a fold of the platform's rules", () => {
  const rules = Array.from({ length: 21 }, (_, i) => ({
    id: `m${i}`,
    name: `role link ${i}`,
    href: `/rules/m${i}`,
  }));

  it("reads nothing until opened, then twenty at a time", async () => {
    const asked: string[][] = [];
    server.use(
      http.get("*/reads/iam-rules", ({ request }) => {
        const ids = new URL(request.url).searchParams.get("ids")!.split(",");
        asked.push(ids);
        return HttpResponse.json({
          links: {
            m0: {
              role: "member",
              scope: "organization",
              principal: SAM,
              resource: ORG,
            },
          },
        });
      }),
    );
    render(
      <LocaleProvider locale="en">
        <ManagedRuleGroup
          org="acme"
          group={{
            key: "members",
            title: "Member roles",
            about: "about",
            count: rules.length,
            links: true,
            rules,
          }}
          names={NAMES}
        />
      </LocaleProvider>,
    );
    expect(asked).toEqual([]);

    await userEvent.click(screen.getByRole("button", { name: /Member roles/ }));

    expect(
      await screen.findByRole("link", {
        name: "Sam: Member of the organization",
      }),
    ).toHaveAttribute("href", "/rules/m0");
    // One that was not answered keeps its name.
    expect(
      screen.getByRole("link", { name: "role link 1" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "role link 20" })).toBeNull();
    expect(asked.map((ids) => ids.length)).toEqual([20]);

    await userEvent.click(screen.getByRole("button", { name: "Show more" }));

    expect(
      screen.getByRole("link", { name: "role link 20" }),
    ).toBeInTheDocument();
    expect(asked.map((ids) => ids.length)).toEqual([20, 1]);
  });
});
