import { readdirSync } from "node:fs";
import path from "node:path";

import { describe, expect, it } from "vitest";

import { GET } from "@/app/excalidraw/fonts/[...file]/route";

const ask = (file: string[]) =>
  GET(new Request("http://localhost/excalidraw/fonts"), {
    params: Promise.resolve({ file }),
  });

describe("the canvas editor's fonts", () => {
  it("serves a font of the Excalidraw package from this app", async () => {
    const folder = path.join(
      process.cwd(),
      "node_modules/@excalidraw/excalidraw/dist/prod/fonts/Excalifont",
    );
    const name = readdirSync(folder).find((file) => file.endsWith(".woff2"));
    expect(name).toBeDefined();

    const response = await ask(["Excalifont", name!]);

    expect(response.status).toBe(200);
    expect(response.headers.get("content-type")).toBe("font/woff2");
    expect((await response.arrayBuffer()).byteLength).toBeGreaterThan(0);
  });

  it("serves nothing above the fonts or that is no font", async () => {
    const name = readdirSync(
      path.join(
        process.cwd(),
        "node_modules/@excalidraw/excalidraw/dist/prod/fonts/Excalifont",
      ),
    ).find((file) => file.endsWith(".woff2"))!;
    // A climb is refused even where it would come back to a font.
    expect((await ask(["..", "fonts", "Excalifont", name])).status).toBe(404);
    expect((await ask(["..", "index.js"])).status).toBe(404);
    expect((await ask(["Excalifont", "..", "..", "index.css"])).status).toBe(
      404,
    );
    expect((await ask(["Excalifont"])).status).toBe(404);
    expect((await ask(["Excalifont", "missing.woff2"])).status).toBe(404);
  });
});
