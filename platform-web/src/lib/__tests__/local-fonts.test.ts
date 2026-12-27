import { describe, expect, it } from "vitest";

import { keepFontsLocal } from "../local-fonts";

const OWN = "url(http://console/excalidraw/fonts/A.woff2) format('woff2')";

describe("the canvas editor's fonts", () => {
  it("are made without the copy on another site", () => {
    const made: unknown[] = [];
    const on = {
      FontFace: class {
        constructor(_family: string, source: unknown) {
          made.push(source);
        }
      } as unknown as typeof FontFace,
    };

    keepFontsLocal(on);
    new on.FontFace(
      "A",
      `${OWN}, url(https://esm.sh/@excalidraw/excalidraw@0.18.1/dist/prod/fonts/A.woff2) format('woff2')`,
    );

    expect(made).toEqual([OWN]);
  });
});
