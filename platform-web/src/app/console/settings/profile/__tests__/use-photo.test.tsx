import { renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const refresh = vi.hoisted(() => vi.fn());

vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh }) }));

const { usePhoto } = await import("../_components/use-photo");

const port = (uploads: boolean, path?: string) =>
  renderHook(() => usePhoto(uploads, path)).result.current;

afterEach(() => {
  vi.unstubAllGlobals();
  refresh.mockClear();
});

describe("the profile's photo", () => {
  it("offers nothing where the deployment takes no photo and there is none", () => {
    expect(port(false)).toBeUndefined();
  });

  it("is taken away alone where the deployment takes no photo", async () => {
    const fetched = vi.fn(async () => new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetched);

    const photo = port(false, "/v1/photos/a");
    await photo?.remove();

    expect(photo?.save).toBeUndefined();
    expect(photo?.url).toBe("/api/v1/photos/a");
    expect(fetched).toHaveBeenCalledWith("/api/v1/me/photo", {
      method: "DELETE",
    });
    expect(refresh).toHaveBeenCalled();
  });

  it("is read through the console's own origin", () => {
    expect(port(true, "/v1/photos/a")?.url).toBe("/api/v1/photos/a");
    expect(port(true)?.url).toBeUndefined();
  });

  it("sends the framed square as it is, and reads the page again", async () => {
    const fetched = vi.fn(async () => new Response("{}"));
    vi.stubGlobal("fetch", fetched);
    const square = new Blob(["x"], { type: "image/jpeg" });

    await port(true)?.save?.(square);

    expect(fetched).toHaveBeenCalledWith("/api/v1/me/photo", {
      method: "PUT",
      headers: { "content-type": "image/jpeg" },
      body: square,
    });
    expect(refresh).toHaveBeenCalled();
  });

  it("fails where garam refuses, so the screen says so", async () => {
    vi.stubGlobal("fetch", async () => new Response("{}", { status: 503 }));

    await expect(port(true)?.remove()).rejects.toThrow("503");
    expect(refresh).not.toHaveBeenCalled();
  });
});
