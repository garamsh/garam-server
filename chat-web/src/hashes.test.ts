import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { afterAll, beforeAll, beforeEach, expect, test } from "vitest";

// @ts-expect-error: the script is plain JavaScript.
import { listOf, served } from "../build/hashes.mjs";

const release = {
  "index.html": "<title>garam</title>",
  "assets/app.js": "app",
  "licenses/a.txt": "licence",
};

const scratch = mkdtempSync(join(tmpdir(), "chat-web-hashes-"));
let list: string;
let files: Record<string, string>;
let server: Server;
let origin: string;
const asked: string[] = [];

beforeAll(async () => {
  for (const [path, body] of Object.entries(release)) {
    mkdirSync(join(scratch, path, ".."), { recursive: true });
    writeFileSync(join(scratch, path), body);
  }
  list = listOf(scratch);
  server = createServer((request, response) => {
    asked.push(request.url!);
    // As the chat's server answers: the page at the root alone.
    if (request.url === "/index.html") {
      response.writeHead(301, { location: "./" }).end();
      return;
    }
    const path = request.url === "/" ? "index.html" : request.url!.slice(1);
    if (files[path] === undefined) response.writeHead(404).end("no such file");
    else response.end(files[path]);
  });
  await new Promise<void>((done) => server.listen(0, "127.0.0.1", done));
  origin = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});

beforeEach(() => {
  files = { ...release };
  asked.length = 0;
});

afterAll(() => {
  server.close();
  rmSync(scratch, { recursive: true, force: true });
});

test("a list names every file of a build with the hash of its bytes", () => {
  expect(list.split("\n")).toEqual([
    expect.stringMatching(/^[0-9a-f]{64} {2}assets\/app\.js$/),
    expect.stringMatching(/^[0-9a-f]{64} {2}index\.html$/),
    expect.stringMatching(/^[0-9a-f]{64} {2}licenses\/a\.txt$/),
    "",
  ]);
});

test("a directory with no page is not a build", () => {
  expect(() => listOf(join(scratch, "assets"))).toThrow("holds no index.html");
});

test("an origin serving a release's files matches it among others", async () => {
  const older = list.replace(/^[0-9a-f]{64}(?= {2}index)/m, "0".repeat(64));
  await expect(
    served(origin, [
      ["older", older],
      ["this", list],
    ]),
  ).resolves.toBe("this");
});

test.each([
  ["the page is changed", "index.html", "<title>garam</title><script>"],
  ["a script is changed", "assets/app.js", "app, changed"],
  ["a file is gone", "licenses/a.txt", undefined],
])("an origin where %s serves no release", async (_, path, body) => {
  if (body === undefined) delete files[path];
  else files[path] = body;
  await expect(served(origin, [["this", list]])).rejects.toThrow(
    "no release's",
  );
});

test("no list matches no origin", async () => {
  await expect(served(origin, [])).rejects.toThrow("no release's");
});

test("a redirect is not followed, though its target serves the files", async () => {
  const redirecting = createServer((request, response) => {
    response.writeHead(302, { location: `${origin}${request.url}` }).end();
  });
  await new Promise<void>((done) => redirecting.listen(0, "127.0.0.1", done));
  const { port } = redirecting.address() as AddressInfo;
  await expect(
    served(`http://127.0.0.1:${port}`, [["this", list]]),
  ).rejects.toThrow("status 302");
  redirecting.close();
});

test("an origin that cannot be read fails", async () => {
  await expect(
    served("http://127.0.0.1:1", [["this", list]]),
  ).rejects.toThrow();
});

test("a line that is not a list's fails", async () => {
  await expect(served(origin, [["this", "<html>"]])).rejects.toThrow(
    "not a line",
  );
});
