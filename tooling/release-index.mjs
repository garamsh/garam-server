// Prints the release storage's `index.json` with one release added
// (ADR-0231). Usage:
//
//   node tooling/release-index.mjs <version> <prerelease:true|false> <dist-dir> [<current-index.json>]
//
// Every `.deb`, `.rpm` and `.pkg.tar.zst` in <dist-dir> becomes a file
// of the release, with its size and sha256; a `<file>.sig` beside it is
// recorded as its detached signature. The package name before the first
// `-` or `_` is the product, `garam` or `mvmd`. A release already in
// the current index under this version is merged per product; the
// newest version stays first.
// A file name the download page would refuse, a package of another
// product, or a directory without a package is refused and nothing is
// printed.
import { createHash } from "node:crypto";
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join } from "node:path";

const SAFE_NAME = /^[A-Za-z0-9][A-Za-z0-9._+~-]*$/u;

export function buildIndex({ version, prerelease, dist, current, now }) {
  const files = readdirSync(dist)
    .filter((n) => /\.(deb|rpm|pkg\.tar\.zst)$/u.test(n))
    .sort()
    .map((name) => {
      if (!SAFE_NAME.test(name)) {
        throw new Error(
          `file name ${name} is not one the download page accepts`,
        );
      }
      const product = /^(garam|mvmd)[-_]/u.exec(name)?.[1];
      if (!product)
        throw new Error(`${name} is neither a garam nor an mvmd package`);
      const path = join(dist, name);
      return {
        name,
        product,
        kind: name.endsWith(".deb")
          ? "deb"
          : name.endsWith(".rpm")
            ? "rpm"
            : "arch",
        size: statSync(path).size,
        sha256: createHash("sha256").update(readFileSync(path)).digest("hex"),
        signature: existsSync(`${path}.sig`) ? `${name}.sig` : null,
      };
    });
  if (files.length === 0)
    throw new Error(`no package in ${dist}: nothing published`);
  const releases = current?.releases ?? [];
  const same = releases.find((r) => r.version === version);
  // garam and mvmd publish under one version from two repositories, so
  // a version is merged per product: this run replaces the files of the
  // products it carries and keeps those of the others.
  const products = new Set(files.map((f) => f.product));
  const kept = (same?.files ?? []).filter((f) => !products.has(f.product));
  return {
    releases: [
      {
        version,
        prerelease,
        date: now.toISOString().replace(/\.\d+Z$/u, "Z"),
        files: [...kept, ...files],
      },
      ...releases.filter((r) => r.version !== version),
    ],
  };
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const [version, prerelease, dist, currentPath] = process.argv.slice(2);
  try {
    if (!version || !dist || !["true", "false"].includes(prerelease)) {
      throw new Error(
        "takes <version> <prerelease true|false> <dist-dir> [<current-index>]",
      );
    }
    // A path that is given must hold the index: an empty or unreadable
    // one is an error and never an empty list.
    const current = currentPath
      ? JSON.parse(readFileSync(currentPath, "utf8"))
      : undefined;
    if (currentPath && !Array.isArray(current?.releases)) {
      throw new Error(`${currentPath} is not a release index`);
    }
    const index = buildIndex({
      version,
      prerelease: prerelease === "true",
      dist,
      current,
      now: new Date(),
    });
    process.stdout.write(`${JSON.stringify(index, null, 2)}\n`);
  } catch (error) {
    process.stderr.write(`release-index: ${error.message}\n`);
    process.exit(1);
  }
}
