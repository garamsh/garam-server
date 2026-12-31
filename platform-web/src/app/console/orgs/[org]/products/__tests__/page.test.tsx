import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import ProductsPage from "@/app/console/orgs/[org]/products/page";
import ProductPage from "@/app/console/orgs/[org]/products/[product]/page";
import ProductOrderPage from "@/app/console/orgs/[org]/products/[product]/orders/[order]/page";
import {
  API_URL,
  acme,
  alice,
  answerPermissionChecks,
} from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ refresh: () => {} }),
  usePathname: () => "/console/orgs/acme/products",
  useSearchParams: () => new URLSearchParams(),
}));
const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const PRODUCT = "11111111-1111-1111-1111-111111111111";
const DESIGN = "22222222-2222-2222-2222-222222222222";
const SHIP = "33333333-3333-3333-3333-333333333333";
const promotion = {
  title: "",
  summary: "",
  introduction: "",
  hasImage: false,
  kind: "other",
  durationHours: 0,
};
const product = {
  id: PRODUCT,
  org: acme.grn,
  name: "Mug",
  manager: alice.grn,
  promotion,
  published: false,
  processes: 2,
  openItems: 1,
  createdAt: "2026-12-13T00:00:00Z",
};

function params(extra: Record<string, string> = {}) {
  return {
    params: Promise.resolve({ org: "acme", product: PRODUCT }),
    searchParams: Promise.resolve(extra),
  };
}

function board() {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/products/${PRODUCT}/board`, () =>
      HttpResponse.json({
        product,
        processes: [
          {
            id: DESIGN,
            product: PRODUCT,
            name: "Design",
            owner: alice.grn,
            next: [SHIP],
          },
          {
            id: SHIP,
            product: PRODUCT,
            name: "Ship",
            owner: alice.grn,
            next: [],
          },
        ],
        items: [
          {
            id: "44444444-4444-4444-4444-444444444444",
            product: PRODUCT,
            process: DESIGN,
            title: "Sketch the handle",
            content: "",
            state: "open",
            subItems: [],
            changedAt: "2026-12-13T00:00:00Z",
          },
        ],
      }),
    ),
  );
}

describe("products section", () => {
  it("lists the products with their open items and Store state", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/products`, () =>
        HttpResponse.json({ products: [product] }),
      ),
      answerPermissionChecks(() => "allow"),
    );
    await renderServerComponent(
      ProductsPage({ params: Promise.resolve({ org: "acme" }) }),
    );

    const link = screen.getByRole("link", { name: /Mug/ });
    expect(link).toHaveAttribute(
      "href",
      `/console/orgs/acme/products/${PRODUCT}`,
    );
    const row = link.closest('[data-slot="settings-row"]');
    expect(row).toHaveTextContent("1 open");
    expect(row).toHaveTextContent("Not in Store");
    expect(
      screen.getByRole("button", { name: "Create product" }),
    ).toBeVisible();
  });

  it.each([
    [12, 100, "12 of 100 orders received this month", false],
    [100, 100, "100 of 100 orders received this month", true],
    [12, undefined, "12 orders received this month", false],
  ])(
    "says the orders received against the limit the organization set, and when they are all taken (%d of %s)",
    async (received, limit, text, full) => {
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/products`, () =>
          HttpResponse.json({ products: [product] }),
        ),
        http.get(`${API_URL}/v1/orgs/acme/product-limits`, () =>
          HttpResponse.json({
            ...(limit === undefined ? {} : { ordersPerMonth: limit }),
            received,
            botMinutes: 0,
            since: "2026-12-01T00:00:00Z",
            until: "2027-01-01T00:00:00Z",
          }),
        ),
        answerPermissionChecks(() => "allow"),
      );
      await renderServerComponent(
        ProductsPage({ params: Promise.resolve({ org: "acme" }) }),
      );

      expect(screen.getByText(new RegExp(text))).toBeVisible();
      expect(screen.queryByText(/no new order is accepted/) !== null).toBe(
        full,
      );
      expect(
        screen.getByRole("button", { name: "Order limits" }),
      ).toBeVisible();
    },
  );

  it.each([
    [130, 3, /2 h 10 min of 3 h on orders/, false],
    [180, 3, /3 h 0 min of 3 h on orders/, true],
    [75, undefined, /1 h 15 min on orders/, false],
  ])(
    "says the time the bots spent on orders against the hours the organization set (%d min of %s h)",
    async (botMinutes, hours, text, full) => {
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/products`, () =>
          HttpResponse.json({ products: [product] }),
        ),
        http.get(`${API_URL}/v1/orgs/acme/product-limits`, () =>
          HttpResponse.json({
            ...(hours === undefined ? {} : { botHoursPerMonth: hours }),
            received: 1,
            botMinutes,
            since: "2026-12-01T00:00:00Z",
            until: "2027-01-01T00:00:00Z",
          }),
        ),
        answerPermissionChecks(() => "allow"),
      );
      await renderServerComponent(
        ProductsPage({ params: Promise.resolve({ org: "acme" }) }),
      );

      expect(screen.getByText(text)).toBeVisible();
      expect(
        screen.queryByText(/hours set for this month are spent/) !== null,
      ).toBe(full);
    },
  );

  it("says the person's daily limit and offers no edit to one who may not manage", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/products`, () =>
        HttpResponse.json({ products: [product] }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/product-limits`, () =>
        HttpResponse.json({
          ordersPerPersonPerDay: 3,
          received: 1,
          botMinutes: 0,
          since: "2026-12-01T00:00:00Z",
          until: "2027-01-01T00:00:00Z",
        }),
      ),
      answerPermissionChecks(() => "deny"),
    );
    await renderServerComponent(
      ProductsPage({ params: Promise.resolve({ org: "acme" }) }),
    );

    expect(
      screen.getByText(/One person may place 3 orders a day/),
    ).toBeVisible();
    expect(screen.queryByRole("button", { name: "Order limits" })).toBeNull();
  });

  it("says a refused read rather than an empty list", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/products`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await renderServerComponent(
      ProductsPage({ params: Promise.resolve({ org: "acme" }) }),
    );

    expect(screen.queryByText("No products")).not.toBeInTheDocument();
  });

  it("says what a product is, and offers making the first one alone", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/products`, () =>
        HttpResponse.json({ products: [] }),
      ),
      answerPermissionChecks(() => "allow"),
    );
    await renderServerComponent(
      ProductsPage({ params: Promise.resolve({ org: "acme" }) }),
    );

    expect(screen.getByText("No products")).toBeVisible();
    expect(
      screen.getByText(
        "A product is something your organization makes and offers to others.",
      ),
    ).toBeVisible();
    expect(
      screen.getAllByRole("button", { name: "Create product" }),
    ).toHaveLength(1);
    expect(screen.queryByText("0")).toBeNull();
  });

  it("lays the board out as a column per process", async () => {
    board();
    await renderServerComponent(ProductPage(params()));

    const design = screen.getByRole("region", { name: "Design" });
    expect(within(design).getByText("Sketch the handle")).toBeVisible();
    expect(within(design).getByText("Working")).toBeVisible();
    expect(
      within(design).getByRole("button", { name: "Hand on to Ship" }),
    ).toBeVisible();
    expect(screen.getByRole("region", { name: "Ship" })).toBeVisible();
  });

  it("hands an item on with the process it goes to", async () => {
    board();
    const posted: unknown[] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/product-items/44444444-4444-4444-4444-444444444444/hand-on`,
        async ({ request }) => {
          posted.push(await request.json());
          return HttpResponse.json({});
        },
      ),
    );
    await renderServerComponent(ProductPage(params()));

    await userEvent
      .setup()
      .click(screen.getByRole("button", { name: "Hand on to Ship" }));

    await vi.waitFor(() => expect(posted).toEqual([{ next: [SHIP] }]));
  });

  it("shows the About tab's promotion form", async () => {
    board();
    await renderServerComponent(ProductPage(params({ tab: "about" })));

    expect(screen.getByLabelText("Title in the Store")).toBeVisible();
    expect(screen.getByRole("button", { name: "Show in Store" })).toBeVisible();
  });

  it("lists the orders a product received with their states", async () => {
    board();
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/products/${PRODUCT}/orders`, () =>
        HttpResponse.json({
          orders: [
            {
              id: "o-1",
              product: PRODUCT,
              productName: "Mug",
              maker: "acme",
              placedBy: alice.grn,
              for: "organization",
              forSubject: acme.grn,
              title: "Twelve mugs",
              request: "Blue, please",
              state: "delivered",
              result: "Shipped Monday",
              placedAt: "2026-12-13T00:00:00Z",
              turn: "maker",
              files: [],
              deliveredAt: "2026-12-14T00:00:00Z",
            },
          ],
        }),
      ),
    );
    await renderServerComponent(ProductPage(params({ tab: "orders" })));

    expect(screen.getByText("Twelve mugs")).toBeVisible();
    expect(screen.getByText("Delivered")).toBeVisible();
    expect(screen.getByText("acme, organization")).toBeVisible();
    expect(screen.getByText(/Shipped Monday/)).toBeVisible();
  });

  const received = {
    id: "o-1",
    product: PRODUCT,
    productName: "Mug",
    maker: "acme",
    placedBy: alice.grn,
    for: "bot",
    forSubject: alice.grn,
    title: "Twelve mugs",
    request: "Blue, please",
    state: "open",
    result: "",
    placedAt: "2026-12-13T00:00:00Z",
    turn: "maker",
    files: [],
  };

  it("counts the orders on the tab and says who each is from, in Korean", async () => {
    language.value = "ko";
    try {
      board();
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/products/${PRODUCT}/orders`, () =>
          HttpResponse.json({ orders: [received] }),
        ),
      );
      await renderServerComponent(ProductPage(params({ tab: "orders" })));

      expect(screen.getByRole("link", { name: "주문 1" })).toBeVisible();
      expect(screen.getByText("alice, 봇")).toBeVisible();
      expect(screen.getByRole("link", { name: "열기" })).toHaveAttribute(
        "href",
        `/console/orgs/acme/products/${PRODUCT}/orders/o-1`,
      );
    } finally {
      language.value = "en";
    }
  });

  it("shows a received order with its steps and conversation and lets the maker write", async () => {
    board();
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/product-orders/o-1`, () =>
        HttpResponse.json({
          order: received,
          files: [],
          steps: [{ process: DESIGN, at: "2026-12-13T01:00:00Z" }],
          messages: [
            {
              id: "m-1",
              author: alice.grn,
              side: "orderer",
              kind: "change",
              body: "Make them taller",
              at: "2026-12-13T02:00:00Z",
            },
          ],
        }),
      ),
    );
    const sent = vi.fn();
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/product-orders/o-1/messages`,
        async ({ request }) => {
          sent(await request.json());
          return HttpResponse.json({}, { status: 201 });
        },
      ),
    );
    await renderServerComponent(
      ProductOrderPage({
        params: Promise.resolve({
          org: "acme",
          product: PRODUCT,
          order: "o-1",
        }),
      }),
    );

    expect(screen.getByText("Blue, please")).toBeVisible();
    expect(screen.getByText(/Design/)).toBeVisible();
    expect(screen.getByText("Make them taller")).toBeVisible();
    expect(screen.getByText(/Asked for changes/)).toBeVisible();

    const user = userEvent.setup();
    await user.click(
      await screen.findByRole("button", { name: "Write to the orderer" }),
    );
    await user.type(screen.getByLabelText("Message"), "On it");
    await user.click(screen.getByRole("button", { name: "Send" }));
    await vi.waitFor(() =>
      expect(sent).toHaveBeenCalledWith({ body: "On it" }),
    );
  });
});
