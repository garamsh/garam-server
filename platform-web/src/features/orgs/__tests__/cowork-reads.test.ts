import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { HELD_MS, ordering } from "@/features/orgs/api/cowork-order";
import { getPage, listVersions } from "@/features/orgs/api/cowork-reads";
import { coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

const PAGE = `${API_URL}/v1/orgs/acme/cowork/pages/p-plan`;

describe("the Cowork reads in the browser", () => {
  it("answers one while another is still out", async () => {
    let release = () => {};
    const held = new Promise<void>((done) => (release = done));
    server.use(
      http.get(PAGE, async () => {
        await held;
        return HttpResponse.json(coworkPage({ id: "p-plan", title: "Plan" }));
      }),
      http.get(`${PAGE}/versions`, () => HttpResponse.json({ versions: [] })),
    );
    const page = vi.fn();

    const slow = getPage("acme", "p-plan").then(page);

    await expect(listVersions("acme", "p-plan")).resolves.toMatchObject({
      ok: true,
    });
    expect(page).not.toHaveBeenCalled();
    release();
    await slow;
    expect(page).toHaveBeenCalledOnce();
  });

  it("sends a read only after the write made before it", async () => {
    let asked = false;
    server.use(
      http.get(`${PAGE}/versions`, () => {
        asked = true;
        return HttpResponse.json({ versions: [] });
      }),
    );
    let save = () => {};
    const writes = ordering({
      save: () => new Promise<void>((done) => (save = done)),
    });
    const saving = writes.save();

    const read = listVersions("acme", "p-plan");

    await new Promise((done) => setTimeout(done, 20));
    expect(asked).toBe(false);
    save();
    await saving;
    await expect(read).resolves.toMatchObject({ ok: true });
  });

  it("stops holding reads for a write nobody answers", async () => {
    server.use(
      http.get(`${PAGE}/versions`, () => HttpResponse.json({ versions: [] })),
    );
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    void ordering({ save: () => new Promise<void>(() => {}) }).save();
    const read = listVersions("acme", "p-plan");

    await vi.advanceTimersByTimeAsync(HELD_MS);
    vi.useRealTimers();

    await expect(read).resolves.toMatchObject({ ok: true });
  });

  it("refuses a read once signed out, sending to sign in once", async () => {
    server.use(
      http.get("*/reads/cowork/:name", () =>
        HttpResponse.json({ ok: false, status: 401 }, { status: 401 }),
      ),
    );
    const assign = vi.fn();
    vi.spyOn(window, "location", "get").mockReturnValue({
      ...window.location,
      assign,
    });

    for (let read = 0; read < 2; read++) {
      await expect(listVersions("acme", "p-plan")).resolves.toMatchObject({
        ok: false,
        status: 401,
      });
    }

    expect(assign).toHaveBeenCalledOnce();
    vi.restoreAllMocks();
  });
});
