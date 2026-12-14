import { readFile } from "node:fs/promises";
import path from "node:path";

/**
 * The canvas editor's fonts, from the Excalidraw package this app
 * depends on, so a canvas draws without reaching another site
 * (ADR-0285). The build names where the package sits under the
 * workspace's root (`EXCALIDRAW_PACKAGE`, `next.config.ts`), which is
 * this app's parent here and in the standalone server; where it is not
 * built, as under Vitest, the package is read through this app's
 * `node_modules`. A name is one `.woff2` file under a font's folder,
 * nothing above it.
 */
const PACKAGE = process.env.EXCALIDRAW_PACKAGE
  ? path.join(process.cwd(), "..", process.env.EXCALIDRAW_PACKAGE)
  : path.join(process.cwd(), "node_modules", "@excalidraw", "excalidraw");
const FONTS = path.join(PACKAGE, "dist", "prod", "fonts");

const PART = /^[\w.-]+$/;

export async function GET(
  _request: Request,
  { params }: { params: Promise<{ file: string[] }> },
) {
  const { file } = await params;
  const named =
    file.length > 0 &&
    file.every((part) => PART.test(part) && part !== "." && part !== "..") &&
    file[file.length - 1].endsWith(".woff2");
  if (!named) return new Response(null, { status: 404 });
  try {
    const bytes = await readFile(path.join(FONTS, ...file));
    return new Response(new Uint8Array(bytes), {
      headers: {
        "content-type": "font/woff2",
        // A font's name carries its content's hash.
        "cache-control": "public, max-age=31536000, immutable",
      },
    });
  } catch {
    return new Response(null, { status: 404 });
  }
}
