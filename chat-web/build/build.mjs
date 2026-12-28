// The build: static files with nothing inside the page but references,
// each script and style under the hash of its bytes, so that a browser
// runs none but those (ADR-0460). The same sources give the same bytes.

import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import {
  copyFileSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { basename, dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { build } from "esbuild";

const root = fileURLToPath(new URL("..", import.meta.url));
const require = createRequire(import.meta.url);

// The script, and the pictures it shows, each under the hash of its
// bytes.
async function script(into) {
  // One file and no chunks: a chunk a script imports would be read with
  // no hash, which the server's Integrity-Policy refuses.
  const result = await build({
    absWorkingDir: root,
    entryPoints: ["src/main.tsx"],
    bundle: true,
    format: "esm",
    minify: true,
    jsx: "automatic",
    define: { "process.env.NODE_ENV": '"production"' },
    legalComments: "none",
    loader: { ".webp": "file" },
    assetNames: "[name]-[hash]",
    publicPath: "/assets",
    outdir: join(into, "assets"),
    write: false,
  });
  for (const file of result.outputFiles) {
    if (file.path.endsWith(".webp")) writeFileSync(file.path, file.contents);
  }
  return result.outputFiles.find((file) => file.path.endsWith(".js")).contents;
}

function style() {
  const scratch = mkdtempSync(join(tmpdir(), "chat-web-"));
  try {
    const cli = require.resolve("@tailwindcss/cli/package.json");
    const bin = join(cli, "..", require(cli).bin.tailwindcss);
    const out = join(scratch, "app.css");
    execFileSync(
      process.execPath,
      [bin, "-i", "src/styles.css", "-o", out, "--minify"],
      {
        cwd: root,
        stdio: ["ignore", "ignore", "inherit"],
      },
    );
    return readFileSync(out);
  } finally {
    rmSync(scratch, { recursive: true, force: true });
  }
}

// The design package names Pretendard and leaves its page to serve it:
// the subsets are copied, for the browser to fetch those it draws with.
function fonts(into) {
  const sheet =
    require.resolve("pretendard/dist/web/variable/pretendardvariable-dynamic-subset.css");
  mkdirSync(join(into, "assets", "fonts"));
  return Buffer.from(
    readFileSync(sheet, "utf8").replace(/url\(([^)]*)\)/g, (_, path) => {
      const name = basename(path);
      copyFileSync(
        join(dirname(sheet), path),
        join(into, "assets", "fonts", name),
      );
      return `url(/assets/fonts/${name})`;
    }),
  );
}

// The licences of the code and font whose notices have to go with them.
function notices(into) {
  mkdirSync(join(into, "licenses"));
  copyFileSync(
    join(root, "licenses/qrcode-generator.txt"),
    join(into, "licenses/qrcode-generator.txt"),
  );
  // Beside the sheet's package, which exports no path to it.
  const sheet =
    require.resolve("pretendard/dist/web/variable/pretendardvariable-dynamic-subset.css");
  copyFileSync(
    join(dirname(sheet), "../../LICENSE.txt"),
    join(into, "licenses/pretendard.txt"),
  );
}

function emit(into, extension, bytes) {
  const name = `assets/app-${createHash("sha256").update(bytes).digest("hex").slice(0, 16)}.${extension}`;
  writeFileSync(join(into, name), bytes);
  return {
    path: `/${name}`,
    integrity: `sha384-${createHash("sha384").update(bytes).digest("base64")}`,
  };
}

export async function buildInto(into) {
  rmSync(into, { recursive: true, force: true });
  mkdirSync(join(into, "assets"), { recursive: true });
  const js = emit(into, "js", await script(into));
  const css = emit(into, "css", Buffer.concat([style(), fonts(into)]));
  notices(into);
  writeFileSync(
    join(into, "index.html"),
    `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>garam</title>
<link rel="stylesheet" href="${css.path}" integrity="${css.integrity}">
<script type="module" src="${js.path}" integrity="${js.integrity}"></script>
</head>
<body>
<div id="root"></div>
</body>
</html>
`,
  );
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  await buildInto(join(root, "dist"));
}
