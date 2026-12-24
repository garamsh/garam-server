import { render, renderHook } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { DrawerActions } from "@/app/console/_components/cowork/drawer-actions";
import { dropPorts } from "@/app/console/_components/cowork/ports";
import { usePageActions } from "@/app/console/_components/page-actions";
import type { WirePage } from "@/features/orgs/actions";
import { coworkEn as en } from "@/lib/messages/cowork.en";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

const at = vi.hoisted(() => ({ path: "/console/orgs/acme/cowork/p-plan" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ refresh: () => {}, push: () => {} }),
  usePathname: () => at.path,
}));

const sheet = { properties: [], views: [] };
const PLAN = coworkPage({ id: "p-plan", title: "Plan", sheet });
const make = en["cowork.w.drawer.new"];
const mark = en["cowork.w.makeDrawer"];

/** What the palette lists while the commands are mounted over `page`. */
function listed(page: ReturnType<typeof coworkPage>, mayWrite = true) {
  render(
    <LocaleProvider locale="en">
      <DrawerActions
        org="acme"
        user="grn:root/iam/user/bob"
        tree={[page as unknown as WirePage]}
        mayWrite={mayWrite}
      />
    </LocaleProvider>,
  );
  const { result } = renderHook(() => usePageActions());
  return result.current;
}

afterEach(() => dropPorts());

describe("the palette's drawer commands", () => {
  it("offer a new drawer and the open page's mark", () => {
    expect(listed(PLAN).map((one) => one.label)).toEqual([make, mark]);
  });

  it("offer to make a drawer a page again", () => {
    const drawer = { ...PLAN, sheet: { ...sheet, drawer: true } };

    expect(listed(drawer).map((one) => one.label)).toEqual([
      make,
      en["cowork.w.makePage"],
    ]);
  });

  it.each([
    ["a to-do", { ...PLAN, properties: { status: "todo" } }],
    ["a canvas", { ...PLAN, kind: "canvas" as const }],
    ["read only", { ...PLAN, access: { role: "view" as const, own: true } }],
  ])("mark nothing that is %s", (_, page) => {
    expect(listed(page).map((one) => one.label)).toEqual([make]);
  });

  it("offer no new drawer to one who may not write", () => {
    expect(listed(PLAN, false).map((one) => one.label)).toEqual([mark]);
  });

  it("mark the open page", async () => {
    const sent: unknown[] = [];
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/cowork/pages/p-plan`, () =>
        HttpResponse.json(PLAN),
      ),
      http.put(
        `${API_URL}/v1/orgs/acme/cowork/pages/p-plan/sheet`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json({
            ...PLAN,
            sheet: { ...sheet, drawer: true },
          });
        },
      ),
    );

    listed(PLAN)[1]!.run();

    await vi.waitFor(() =>
      expect(sent).toMatchObject([{ sheet: { drawer: true } }]),
    );
  });
});
