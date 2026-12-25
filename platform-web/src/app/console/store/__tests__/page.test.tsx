import { screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { placeOrder } from "@/features/orgs/actions";
import StorePage from "@/app/console/store/page";
import StoreProductPage from "@/app/console/store/products/[product]/page";
import MyOrdersPage from "@/app/console/store/orders/page";
import MyOrderPage from "@/app/console/store/orders/[order]/page";
import { GET as cover } from "@/app/console/store/cover/[product]/route";
import {
  API_URL,
  acme,
  alice,
  answerPermissionChecks,
} from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ refresh: () => {} }),
}));
const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const PRODUCT = "11111111-1111-1111-1111-111111111111";
const ORDER = "55555555-5555-5555-5555-555555555555";
const storeProduct = {
  id: PRODUCT,
  org: "acme",
  orgName: "Acme",
  name: "Mug",
  title: "Hand-made mug",
  summary: "A mug for your desk",
  introduction: "Thrown and glazed by hand.",
  hasImage: true,
  kind: "other",
  durationHours: 0,
  createdAt: "2026-12-13T00:00:00Z",
};
const order = {
  id: ORDER,
  product: PRODUCT,
  productName: "Mug",
  maker: "acme",
  placedBy: alice.grn,
  for: "me",
  forSubject: "",
  title: "Two mugs",
  request: "Blue, please.",
  state: "delivered",
  result: "Shipped to you.",
  placedAt: "2026-12-13T00:00:00Z",
  deliveredAt: "2026-12-14T00:00:00Z",
  turn: "none",
  files: [],
};

function listProducts() {
  server.use(
    http.get(`${API_URL}/v1/store/products`, ({ request }) => {
      const q = new URL(request.url).searchParams.get("q");
      return HttpResponse.json({
        products: q === "none" ? [] : [storeProduct],
      });
    }),
  );
}

describe("the Store", () => {
  it("shows each published product as a card that opens its page", async () => {
    listProducts();
    await renderServerComponent(
      StorePage({ searchParams: Promise.resolve({}) }),
    );

    const card = screen.getByRole("link", { name: /Hand-made mug/ });
    expect(card).toHaveAttribute("href", `/console/store/products/${PRODUCT}`);
    expect(card).toHaveTextContent("by Acme");
    expect(card.querySelector("img")).toHaveAttribute(
      "src",
      `/console/store/cover/${PRODUCT}`,
    );
  });

  it("says when a search finds nothing, and keeps the query", async () => {
    listProducts();
    await renderServerComponent(
      StorePage({ searchParams: Promise.resolve({ q: "none" }) }),
    );

    expect(screen.getByText("No product found.")).toBeVisible();
    expect(
      screen.getByRole("searchbox", {
        name: "Search products or organizations",
      }),
    ).toHaveValue("none");
  });

  it("holds one line and nothing to narrow while the Store is empty", async () => {
    server.use(
      http.get(`${API_URL}/v1/store/products`, () =>
        HttpResponse.json({ products: [] }),
      ),
    );
    await renderServerComponent(
      StorePage({ searchParams: Promise.resolve({}) }),
    );

    expect(screen.getByText("Nothing in the Store yet.")).toBeVisible();
    expect(screen.queryByRole("searchbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("navigation")).not.toBeInTheDocument();
  });

  it("says the Store in Korean", async () => {
    language.value = "ko";
    try {
      listProducts();
      await renderServerComponent(
        StorePage({ searchParams: Promise.resolve({}) }),
      );
      expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
        "스토어",
      );
    } finally {
      language.value = "en";
    }
  });

  it("offers the person's own name and, where allowed, an organization and a bot", async () => {
    server.use(
      http.get(`${API_URL}/v1/store/products/${PRODUCT}`, () =>
        HttpResponse.json(storeProduct),
      ),
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({ organizations: [acme] }),
      ),
      answerPermissionChecks(() => "allow"),
      http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
        HttpResponse.json({
          bots: [
            {
              grn: "grn:root/iam/org/acme/bot/desk",
              name: "Desk",
              state: "active",
              startedBy: "owner",
              owner: { grn: alice.grn, name: "Alice" },
              createdAt: "2026-12-13T00:00:00Z",
            },
          ],
        }),
      ),
    );
    await renderServerComponent(
      StoreProductPage({ params: Promise.resolve({ product: PRODUCT }) }),
    );

    const chips = screen.getAllByRole("radio").map((chip) => chip.textContent);
    expect(chips).toEqual(["You", "Acme (organization)", "Desk · Acme (bot)"]);
    expect(screen.getByRole("radio", { name: "You" })).toBeChecked();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(
      screen.getByText("Free for now · no payment in this version"),
    ).toBeVisible();
    expect(screen.getByRole("button", { name: "Send order" })).toBeEnabled();
  });

  it("leaves out an organization that denies ordering and a bot of someone else", async () => {
    const bot = (name: string, owner: string, ownerName: string) => ({
      grn: `grn:root/iam/org/acme/bot/${name}`,
      name,
      state: "active",
      startedBy: "owner",
      owner: { grn: owner, name: ownerName },
      createdAt: "2026-12-13T00:00:00Z",
    });
    server.use(
      http.get(`${API_URL}/v1/store/products/${PRODUCT}`, () =>
        HttpResponse.json(storeProduct),
      ),
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({ organizations: [acme] }),
      ),
      answerPermissionChecks(() => "deny"),
      http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
        HttpResponse.json({
          bots: [
            bot("mine", alice.grn, "Alice"),
            bot("theirs", "grn:root/iam/user/kim", "Kim"),
          ],
        }),
      ),
    );
    await renderServerComponent(
      StoreProductPage({ params: Promise.resolve({ product: PRODUCT }) }),
    );

    expect(
      screen.getAllByRole("radio").map((chip) => chip.textContent),
    ).toEqual(["You", "mine · Acme (bot)"]);
    // A denial is an answer, not a failed read.
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("says when the other names could not be read and still orders as the person", async () => {
    server.use(
      http.get(`${API_URL}/v1/store/products/${PRODUCT}`, () =>
        HttpResponse.json(storeProduct),
      ),
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({ organizations: [acme] }),
      ),
      http.post(
        `${API_URL}/v1/orgs/acme/permission-checks`,
        () => new HttpResponse(null, { status: 503 }),
      ),
      http.get(
        `${API_URL}/v1/orgs/acme/registered-bots`,
        () => new HttpResponse(null, { status: 503 }),
      ),
    );
    await renderServerComponent(
      StoreProductPage({ params: Promise.resolve({ product: PRODUCT }) }),
    );

    expect(screen.getByRole("alert")).toHaveTextContent(
      "Couldn’t read the other names you may order in.",
    );
    expect(screen.getAllByRole("radio")).toHaveLength(1);
    expect(screen.getByRole("button", { name: "Send order" })).toBeEnabled();
  });

  it("opens the order it placed", async () => {
    server.use(
      http.post(
        `${API_URL}/v1/store/products/${PRODUCT}/orders`,
        async ({ request }) => {
          const body = (await request.json()) as { for: string; title: string };
          expect(body).toMatchObject({ for: "me", title: "Two mugs" });
          return HttpResponse.json(order, { status: 201 });
        },
      ),
    );
    const form = new FormData();
    form.set("product", PRODUCT);
    form.set("title", "Two mugs");
    form.set("request", "Blue, please.");
    form.set("as", "me");

    await expect(placeOrder({ status: "idle" }, form)).rejects.toThrow(
      `NEXT_REDIRECT:/console/store/orders/${ORDER}`,
    );
  });

  it("says a refused order in words and sends nothing for a name it cannot parse", async () => {
    const form = new FormData();
    form.set("product", PRODUCT);
    form.set("title", "Two mugs");
    form.set("request", "");
    form.set("as", "robot:x");

    expect(await placeOrder({ status: "idle" }, form)).toEqual({
      status: "error",
      message: "The order was not sent. Check it and try again.",
    });
  });

  it("asks the platform for the kind a chip names and keeps it in the search", async () => {
    let asked: string | null = null;
    server.use(
      http.get(`${API_URL}/v1/store/products`, ({ request }) => {
        asked = new URL(request.url).searchParams.get("kind");
        return HttpResponse.json({ products: [storeProduct] });
      }),
    );
    await renderServerComponent(
      StorePage({ searchParams: Promise.resolve({ kind: "design" }) }),
    );

    expect(asked).toBe("design");
    expect(document.querySelector('input[name="kind"]')).toHaveValue("design");
  });

  it("shows how a product is made, how long it takes and who makes it", async () => {
    server.use(
      http.get(`${API_URL}/v1/store/products/${PRODUCT}`, () =>
        HttpResponse.json({
          ...storeProduct,
          durationHours: 48,
          chain: [
            { id: "p1", name: "Sketch", next: ["p2"] },
            { id: "p2", name: "Glaze", next: [] },
          ],
          maker: { products: 3, people: 4, bots: 2 },
        }),
      ),
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({ organizations: [] }),
      ),
    );
    await renderServerComponent(
      StoreProductPage({ params: Promise.resolve({ product: PRODUCT }) }),
    );

    expect(screen.getByText("How it's made")).toBeVisible();
    expect(screen.getByText("Sketch")).toBeVisible();
    expect(screen.getByText(/Glaze/)).toBeVisible();
    expect(screen.getByText("Usually 2 days")).toBeVisible();
    expect(screen.getByText("3 products · 4 people · 2 bots")).toBeVisible();
  });

  it("says it is the person's turn when the maker spoke last on an open order", async () => {
    server.use(
      http.get(`${API_URL}/v1/store/orders`, () =>
        HttpResponse.json({
          orders: [{ ...order, state: "open", turn: "orderer" }],
        }),
      ),
    );
    await renderServerComponent(MyOrdersPage());

    expect(screen.getByRole("link", { name: /Two mugs/ })).toHaveTextContent(
      "Your turn",
    );
  });

  it("lists the person's orders with their state", async () => {
    server.use(
      http.get(`${API_URL}/v1/store/orders`, () =>
        HttpResponse.json({ orders: [order] }),
      ),
    );
    await renderServerComponent(MyOrdersPage());

    const row = screen.getByRole("link", { name: /Two mugs/ });
    expect(row).toHaveAttribute("href", `/console/store/orders/${ORDER}`);
    expect(row).toHaveTextContent("Delivered");
  });

  it("shows an order's steps, results and conversation, and what it may still do", async () => {
    server.use(
      http.get(`${API_URL}/v1/store/orders/${ORDER}`, () =>
        HttpResponse.json({
          order,
          files: [],
          steps: [{ process: "Design", at: "2026-12-13T05:00:00Z" }],
          messages: [
            {
              id: "m1",
              author: alice.grn,
              side: "orderer",
              kind: "change",
              body: "Make it green",
              at: "2026-12-14T01:00:00Z",
            },
          ],
        }),
      ),
    );
    await renderServerComponent(
      MyOrderPage({ params: Promise.resolve({ order: ORDER }) }),
    );

    expect(screen.getByText("Shipped to you.")).toBeVisible();
    expect(screen.getByText(/Design/)).toBeVisible();
    expect(screen.getByText("Make it green")).toBeVisible();
    expect(screen.getByText(/Asked for changes/)).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Ask for changes" }),
    ).toBeVisible();
    // A delivered order is no longer withdrawn.
    expect(screen.queryByRole("button", { name: "Withdraw" })).toBeNull();
  });

  it("offers withdrawal on an open order and nothing on a withdrawn one", async () => {
    for (const [state, withdraw] of [
      ["open", true],
      ["withdrawn", false],
    ] as const) {
      server.use(
        http.get(`${API_URL}/v1/store/orders/${ORDER}`, () =>
          HttpResponse.json({
            order: { ...order, state, result: "", deliveredAt: undefined },
            files: [],
            steps: [],
            messages: [],
          }),
        ),
      );
      const { unmount } = await renderServerComponent(
        MyOrderPage({ params: Promise.resolve({ order: ORDER }) }),
      );
      expect(!!screen.queryByRole("button", { name: "Withdraw" })).toBe(
        withdraw,
      );
      unmount?.();
    }
  });

  it("offers only withdrawal where the maker was deleted, and says so", async () => {
    server.use(
      http.get(`${API_URL}/v1/store/orders/${ORDER}`, () =>
        HttpResponse.json({
          order: {
            ...order,
            state: "open",
            makerDeleted: true,
            deliveredAt: undefined,
          },
          files: [],
          steps: [],
          messages: [],
        }),
      ),
    );
    await renderServerComponent(
      MyOrderPage({ params: Promise.resolve({ order: ORDER }) }),
    );

    expect(screen.getByText(/was deleted, so nobody answers/)).toBeVisible();
    expect(
      screen.getAllByRole("button").map((button) => button.textContent),
    ).toEqual(["Withdraw"]);
    expect(screen.queryByRole("textbox")).toBeNull();
  });
});

describe("a product's cover", () => {
  it("hands the platform's image through", async () => {
    server.use(
      http.get(
        `${API_URL}/v1/store/products/${PRODUCT}/image`,
        () =>
          new HttpResponse(new Uint8Array([1, 2, 3]), {
            headers: { "content-type": "image/png" },
          }),
      ),
    );
    const response = await cover(new Request("http://x"), {
      params: Promise.resolve({ product: PRODUCT }),
    });

    expect(response.status).toBe(200);
    expect(response.headers.get("content-type")).toBe("image/png");
  });

  it("answers not found where the product has none", async () => {
    server.use(
      http.get(
        `${API_URL}/v1/store/products/${PRODUCT}/image`,
        () => new HttpResponse(null, { status: 404 }),
      ),
    );
    const response = await cover(new Request("http://x"), {
      params: Promise.resolve({ product: PRODUCT }),
    });

    expect(response.status).toBe(404);
  });
});
