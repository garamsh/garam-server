import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, vi } from "vitest";

import { kept, narrowedTo } from "@/app/console/_components/tasks/inbox-kept";
import { seen } from "@/features/orgs/api/tasks-served";
import { handlers } from "@/testing/mocks/handlers";

/** The mock backend; a test overrides a route with `server.use`. */
export const server = setupServer(...handlers);

/**
 * The request headers `headers()` answers with. Empty unless a test
 * sets one, and emptied after each.
 */
export const requestHeaders = new Headers();

// `next/headers` is only wired up inside a request; the tests supply a
// session cookie so the API client behaves as it does when signed in.
vi.mock("next/headers", () => ({
  headers: () => Promise.resolve(requestHeaders),
  cookies: () =>
    Promise.resolve({
      get: (name: string) => ({ name, value: "test-session-token" }),
      set: () => {},
      delete: () => {},
    }),
}));

// The query and path of the address a test stands at; a test that
// mocks the router says its own.
vi.mock("next/navigation", async (original) => {
  const { useWindowPathname, useWindowSearchParams } =
    await import("@/testing/address");
  return {
    ...(await original<typeof import("next/navigation")>()),
    usePathname: useWindowPathname,
    useSearchParams: useWindowSearchParams,
  };
});

// `server-only` throws when imported outside a React Server Component.
vi.mock("server-only", () => ({}));

beforeAll(() => server.listen({ onUnhandledRequest: "error" }));
afterEach(() => {
  server.resetHandlers();
  seen.tasks = false;
  // Nor does one test's address open anything in the next.
  if (typeof window !== "undefined") {
    window.history.replaceState(null, "", "/");
  }
  kept.clear();
  narrowedTo.clear();
  for (const name of [...requestHeaders.keys()]) requestHeaders.delete(name);
});
afterAll(() => server.close());
