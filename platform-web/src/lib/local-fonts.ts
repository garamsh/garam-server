// Excalidraw names a copy on esm.sh after each of this app's own fonts
// and offers no way to leave it out. The policy refuses that site
// (ADR-0446), and the browser says so for every font, used or not.
const ELSEWHERE =
  /,\s*url\(["']?https:\/\/esm\.sh\/[^)]*\)(\s*format\([^)]*\))?/g;

/** A font's sources without the copy on another site. */
export const ownSources = (sources: string) => sources.replace(ELSEWHERE, "");

/** Has every font made from here on name only the sources above. */
export function keepFontsLocal(on: { FontFace: typeof FontFace }) {
  const Given = on.FontFace;
  on.FontFace = class extends Given {
    constructor(
      family: string,
      source: string | BufferSource,
      descriptors?: FontFaceDescriptors,
    ) {
      super(
        family,
        typeof source === "string" ? ownSources(source) : source,
        descriptors,
      );
    }
  };
}
