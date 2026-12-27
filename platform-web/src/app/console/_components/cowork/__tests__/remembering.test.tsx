import { render } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { createCoworkPort, type WirePage } from "@/features/orgs/actions";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

import { loseScreens } from "../../remembered";
import { CoworkKeeper, dropPorts, portFor } from "../ports";

const at = vi.hoisted(() => ({ path: "", query: "", refresh: vi.fn() }));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ refresh: at.refresh }),
  usePathname: () => at.path,
  useSearchParams: () => new URLSearchParams(at.query),
}));

const PAGE = `${API_URL}/v1/orgs/acme/cowork/pages/p-plan`;
const PLAN = coworkPage({
  id: "p-plan",
  title: "Launch plan",
  body: "Ship it",
}) as unknown as WirePage;

/** The reads of the page the server is asked for. */
function reads() {
  answerCowork([PLAN as never]);
  const asked = { count: 0 };
  server.use(
    http.get(PAGE, () => {
      asked.count += 1;
      return HttpResponse.json(PLAN);
    }),
  );
  return asked;
}

afterEach(() => {
  dropPorts();
  at.refresh.mockClear();
  at.query = "";
});

describe("what a tab remembers of a page", () => {
  it("answers the opening of a page it was given", async () => {
    const asked = reads();
    const port = createCoworkPort("acme", { timeZone: "UTC" });

    port.recall(PLAN);

    expect((await port.getPage("p-plan")).title).toBe("Launch plan");
    expect(asked.count).toBe(0);
  });

  it.each([403, 404])(
    "takes up no page it was answered %i for",
    async (status) => {
      reads();
      server.use(http.get(PAGE, () => problem(status, "x", "no")));
      const port = createCoworkPort("acme", { timeZone: "UTC" });
      await expect(port.getPage("p-plan")).rejects.toThrow();

      port.recall(PLAN);

      expect(port.wire("p-plan")).toBeUndefined();
      await expect(port.getPage("p-plan")).rejects.toThrow();
    },
  );

  it("keeps a body with the version it was read at", async () => {
    answerCowork([{ ...PLAN, version: 9 } as never]);
    const port = createCoworkPort("acme", { timeZone: "UTC" });
    port.recall(PLAN);

    // A list names the newer version and leaves the body out.
    await port.listPages(null);

    expect(port.wire("p-plan")?.version).toBe(9);
    expect(port.written("p-plan")).toEqual({
      body: "Ship it",
      version: PLAN.version,
    });
  });

  it("keeps what an unkept write is put onto", () => {
    const port = createCoworkPort("acme", { timeZone: "UTC" });
    port.recall(PLAN);

    port.forgetReads(() => true);
    expect(port.wire("p-plan")).toBeDefined();
    port.forgetReads(() => false);
    expect(port.wire("p-plan")).toBeUndefined();
  });

  it("is dropped where the organization changes", () => {
    at.path = "/console/orgs/acme/cowork";
    const shell = render(<CoworkKeeper user="ann" />);
    const port = portFor("ann", "acme");
    port.recall(PLAN);

    at.path = "/console/orgs/globex/cowork";
    shell.rerender(<CoworkKeeper user="ann" />);

    expect(port.wire("p-plan")).toBeUndefined();
    expect(at.refresh).toHaveBeenCalled();
  });

  it("is dropped where an address names another organization", () => {
    at.path = "/console/orgs/acme/cowork";
    const shell = render(<CoworkKeeper user="ann" />);
    const port = portFor("ann", "acme");
    port.recall(PLAN);

    at.path = "/console/chat";
    at.query = "org=globex";
    shell.rerender(<CoworkKeeper user="ann" />);

    expect(port.wire("p-plan")).toBeUndefined();
  });

  it("has the browser's copies dropped where something is lost", () => {
    at.path = "/console";
    render(<CoworkKeeper user="ann" />);

    loseScreens();

    expect(at.refresh).toHaveBeenCalled();
  });

  it("is dropped where the person changes", () => {
    at.path = "/console";
    const shell = render(<CoworkKeeper user="ann" />);
    const port = portFor("ann", "acme");

    shell.rerender(<CoworkKeeper user="ben" />);

    expect(portFor("ann", "acme")).not.toBe(port);
    expect(at.refresh).toHaveBeenCalled();
  });

  it("is dropped where another tab signs another person in", async () => {
    at.path = "/console";
    render(<CoworkKeeper user="ann" />);
    const port = portFor("ann", "acme");
    const tab = new BroadcastChannel("garam-cowork-drafts");

    // A sign-out alone keeps what was written for the same person.
    tab.postMessage({ account: null });
    tab.postMessage({ account: "ann" });
    await new Promise((done) => setTimeout(done, 50));
    expect(portFor("ann", "acme")).toBe(port);
    at.refresh.mockClear();

    tab.postMessage({ account: "ben" });
    await vi.waitFor(() => expect(at.refresh).toHaveBeenCalled());
    expect(portFor("ann", "acme")).not.toBe(port);
    tab.close();
  });
});
