import { axeViolations, expectHydrated, useTheme } from "./axe";
import { expect, test } from "./fixtures";
import { makePage } from "./cowork";

// Home, Permissions and a project's page, Teams, People and
// agents and a person's page, and Places at 390px, in both themes.
// `engineering` and `frontend` are the seeded team and project, and
// `SELF` stands for the signed-in person's identifier.
const ROUTES = [
  { name: "Home", segment: "" },
  { name: "Permissions", segment: "/permissions" },
  { name: "Teams", segment: "/teams" },
  { name: "a team's page", segment: "/teams/engineering" },
  { name: "People", segment: "/people" },
  { name: "Members", segment: "/members" },
  { name: "a person's page", segment: "/people/SELF" },
  { name: "Work", segment: "/work" },
  { name: "Connectors", segment: "/connectors" },
  { name: "a project's page", segment: "/projects/frontend" },
];

test.describe("organization area on a phone", () => {
  for (const route of ROUTES) {
    for (const theme of ["light", "dark"] as const) {
      test(`${route.name} passes axe in the ${theme} theme`, async ({
        page,
        signedIn,
      }) => {
        // An organization with nothing on its Home opens on Chat, so
        // Home is given a to-do to be drawn with.
        if (route.segment === "") {
          await makePage(signedIn, {
            title: "Ship",
            properties: { assignee: signedIn.userGrn },
          });
        }
        await useTheme(page, theme);
        await page.goto(
          `/console/orgs/${signedIn.orgSlug}${route.segment.replace("SELF", signedIn.userSlug)}`,
        );
        await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

        await expectHydrated(page);
        expect(await axeViolations(page)).toEqual([]);
        // Nothing runs off the side of a phone's screen.
        expect(
          await page.evaluate(
            () =>
              document.documentElement.scrollWidth <=
              document.documentElement.clientWidth,
          ),
        ).toBe(true);
      });
    }
  }
});
