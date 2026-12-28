// The hashes of the files a release serves on the chat's origin, and the
// comparison of what an origin serves with them (ADR-0460). A list is
// lines of `<sha256>  <path>`, as sha256sum writes them.
//
//   node hashes.mjs list <dir>              writes the list of a build
//   node hashes.mjs served <origin> <list>… fails unless the origin
//                                           serves one of the lists

import { createHash } from "node:crypto";
import { readdirSync, readFileSync } from "node:fs";
import { join, relative, sep } from "node:path";
import { fileURLToPath } from "node:url";

// The server answers the page at the root, and sends its own name there.
const PAGE = "index.html";

const sha256 = (bytes) => createHash("sha256").update(bytes).digest("hex");

export function listOf(dir) {
  const files = readdirSync(dir, { recursive: true, withFileTypes: true })
    .filter((entry) => !entry.isDirectory())
    .map((entry) =>
      relative(dir, join(entry.parentPath, entry.name)).split(sep).join("/"),
    )
    .sort();
  if (!files.includes(PAGE)) throw new Error(`${dir} holds no ${PAGE}`);
  return files
    .map((path) => `${sha256(readFileSync(join(dir, path)))}  ${path}\n`)
    .join("");
}

function read(list) {
  return new Map(
    list
      .split("\n")
      .filter((line) => line !== "")
      .map((line) => {
        const parts = /^([0-9a-f]{64}) {2}(.+)$/.exec(line);
        if (!parts) throw new Error(`not a line of a list: ${line}`);
        return [parts[2], parts[1]];
      }),
  );
}

// What the origin answers for a path: the hash of the body of a 200, and
// otherwise the status. A redirect is not followed, so no other origin
// answers for this one.
async function answer(origin, path) {
  const url = new URL(`./${path === PAGE ? "" : path}`, `${origin}/`);
  const response = await fetch(url, {
    redirect: "manual",
    signal: AbortSignal.timeout(30_000),
  });
  const body = Buffer.from(await response.arrayBuffer());
  return response.status === 200 ? sha256(body) : `status ${response.status}`;
}

/**
 * The name of the list every file of which the origin serves. lists is
 * [name, text] pairs. It throws where there is none, and where the origin
 * cannot be read.
 */
export async function served(origin, lists) {
  const asked = new Map();
  const at = async (path) => {
    if (!asked.has(path)) asked.set(path, await answer(origin, path));
    return asked.get(path);
  };
  const page = await at(PAGE);
  const differences = [];
  for (const [name, text] of lists) {
    const list = read(text);
    if (list.get(PAGE) !== page) continue;
    let differs;
    for (const [path, hash] of list) {
      if ((await at(path)) !== hash) {
        differs = path;
        break;
      }
    }
    if (differs === undefined) return name;
    differences.push(`${name} differs at ${differs}`);
  }
  throw new Error(
    differences.length > 0
      ? `the origin serves no release's files: ${differences.join(", ")}`
      : `the origin's page is no release's (${page}), of ${lists.length} lists`,
  );
}

async function run([command, ...args]) {
  if (command === "list" && args.length === 1) {
    process.stdout.write(listOf(args[0]));
    return;
  }
  if (command === "served" && args.length >= 1) {
    const [origin, ...files] = args;
    const lists = files.map((file) => [file, readFileSync(file, "utf8")]);
    console.log(
      `served: the files of ${await served(origin.replace(/\/$/, ""), lists)}`,
    );
    return;
  }
  throw new Error("usage: hashes.mjs list <dir> | served <origin> <list>...");
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  await run(process.argv.slice(2)).catch((error) => {
    console.error(
      `hashes: ${error.message}${error.cause ? ` (${error.cause.message})` : ""}`,
    );
    process.exit(1);
  });
}
