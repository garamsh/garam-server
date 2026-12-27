/**
 * The web image a release publishes, which neither app's e2e suite
 * checks in these respects: the image holds no backend address, `/api/*`
 * reaches the backend at the address the container is given (ADR-0009),
 * and the other app's address is likewise the one the container is given
 * rather than one the build held (ADR-0131).
 *
 * GARAM_WEB_IMAGE names the image and APP its app's folder. The
 * containers are on this host's network, so the stub backends below are
 * the ones they reach.
 */
import { execFile, execFileSync } from "node:child_process";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { promisify } from "node:util";

import { expect, test } from "@playwright/test";

const run = promisify(execFile);

const image = process.env.GARAM_WEB_IMAGE ?? "";
const app = process.env.APP ?? "platform-web";

// Each app is told the other's address, and its own where it needs one.
const APPS = {
  "platform-web": {
    other: "GARAM_SITE_URL",
    otherURL: "http://site.image-e2e.invalid",
    sent: "/login",
    own: "GARAM_CONSOLE_URL=http://console.image-e2e.invalid",
  },
  "site-web": {
    other: "GARAM_CONSOLE_URL",
    otherURL: "http://console.image-e2e.invalid",
    sent: "/console/orgs",
    own: "GARAM_SITE_URL=http://site.image-e2e.invalid",
  },
}[app]!;

/** A backend that says which one it is, what reached it and how much. */
function stub(id: string): Server {
  return createServer((request, response) => {
    let bytes = 0;
    request.on("data", (chunk: Buffer) => (bytes += chunk.length));
    request.on("end", () => {
      response.writeHead(200, { "content-type": "text/plain" });
      if (request.url === "/stream") {
        response.write("first\n");
        setTimeout(() => response.end("second\n"), 3000);
        return;
      }
      response.end(`${id} ${request.method} ${request.url} ${bytes}`);
    });
  });
}

async function listen(server: Server): Promise<number> {
  await new Promise<void>((done) => server.listen(0, "127.0.0.1", done));
  return (server.address() as AddressInfo).port;
}

async function freePort(): Promise<number> {
  const server = createServer();
  const port = await listen(server);
  await new Promise((done) => server.close(done));
  return port;
}

const stubs = [stub("a"), stub("b")];
const containers: string[] = [];
let runA = "";
let runB = "";
let runWithout = "";

/** Starts the image with `backend` as GARAM_API_URL, or none. */
async function start(name: string, backend: string | null): Promise<string> {
  const port = await freePort();
  const container = `garam-web-image-${process.pid}-${name}`;
  const env = [
    `PORT=${port}`,
    "HOSTNAME=127.0.0.1",
    `${APPS.other}=${APPS.otherURL}`,
    APPS.own,
    ...(backend ? [`GARAM_API_URL=${backend}`] : []),
  ];
  containers.push(container);
  await run("docker", [
    ...["run", "-d", "--name", container, "--network", "host"],
    ...env.flatMap((e) => ["-e", e]),
    image,
  ]);
  const base = `http://127.0.0.1:${port}`;
  // With no backend address the server answers, with a 500.
  await expect
    .poll(
      async () =>
        (await fetch(`${base}/healthz`).catch(() => null))?.status ?? 0,
      { message: `${name} did not answer /healthz`, timeout: 30_000 },
    )
    .toBeGreaterThan(0);
  return base;
}

test.beforeAll(async () => {
  expect(image, "GARAM_WEB_IMAGE names no image").not.toBe("");
  const [a, b] = await Promise.all(stubs.map(listen));
  runA = await start("a", `http://127.0.0.1:${a}`);
  runB = await start("b", `http://127.0.0.1:${b}`);
  runWithout = await start("without", null);
});

test.afterEach(({}, info) => {
  if (info.status === info.expectedStatus) return;
  for (const container of containers) {
    console.log(execFileSync("docker", ["logs", container]).toString());
  }
});

test.afterAll(async () => {
  for (const container of containers) {
    await run("docker", ["rm", "-f", container]).catch(() => {});
  }
  stubs.forEach((server) => server.close());
});

test("the image holds no backend address", async () => {
  const search = (...words: string[]) =>
    run("docker", [
      ...["run", "--rm", "--entrypoint", "grep", image, "-rIl"],
      ...words.flatMap((word) => ["-e", word]),
      ...[`/app/${app}/server.js`, `/app/${app}/.next`],
    ]).then(
      (found) => found.stdout,
      (error: { code: number }) => {
        if (error.code !== 1) throw error;
        return "";
      },
    );
  expect(await search("garam-api", "api\\.invalid")).toBe("");
  // The name the proxy reads is in the compiled code, so a search that
  // read nothing fails here.
  expect(await search("GARAM_API_URL")).not.toBe("");
});

test("answers its probes", async () => {
  for (const path of ["/healthz", "/readyz"]) {
    expect((await fetch(runA + path)).status, path).toBe(200);
  }
});

test("reaches the backend it is given, with the path as sent", async () => {
  const reached = async (url: string) => (await fetch(url)).text();
  expect(await reached(`${runA}/api/healthz`)).toBe("a GET /healthz 0");
  expect(await reached(`${runB}/api/healthz`)).toBe("b GET /healthz 0");
  expect(await reached(`${runB}/api/v1/orgs/acme/people?limit=5`)).toBe(
    "b GET /v1/orgs/acme/people?limit=5 0",
  );
  // A GRN is one path segment with %2F in it.
  const grn = "v1/orgs/acme/bots/grn%3Aacme%2Fiam%2Fbot%2F1?x=a%2Fb";
  expect(await reached(`${runA}/api/${grn}`)).toBe(`a GET /${grn} 0`);
});

// 4 MiB is past the 1 MiB the backend accepts: what is asked is that the
// web app passes a body on whole.
test("passes a request body on whole", async () => {
  const response = await fetch(`${runA}/api/echo`, {
    method: "POST",
    headers: { "content-type": "application/octet-stream" },
    body: new Uint8Array(4 * 1024 * 1024),
  });
  expect(await response.text()).toBe("a POST /echo 4194304");
});

test("does not hold a streamed response back", async () => {
  const started = Date.now();
  const response = await fetch(`${runA}/api/stream`, {
    headers: { "accept-encoding": "identity" },
  });
  const arrived: [number, string][] = [];
  const reader = response.body!.getReader();
  for (let read = await reader.read(); !read.done; read = await reader.read()) {
    arrived.push([Date.now() - started, Buffer.from(read.value).toString()]);
  }
  expect(arrived.map(([, text]) => text).join("")).toBe("first\nsecond\n");
  expect(arrived[0][0], "the first chunk waited").toBeLessThan(2000);
  expect(arrived.at(-1)![0] - arrived[0][0]).toBeGreaterThanOrEqual(2000);
});

test("sends a visitor to the other app at the address it is given", async () => {
  const response = await fetch(runA + APPS.sent, { redirect: "manual" });
  expect(response.headers.get("location")).toBe(APPS.otherURL + APPS.sent);
});

// No default stands in for the address: the probes fail too, so the
// readiness probe holds such a pod out of service.
test("serves nothing with no backend address", async () => {
  expect((await fetch(`${runWithout}/api/healthz`)).status).toBeGreaterThan(
    499,
  );
  expect((await fetch(`${runWithout}/readyz`)).status).toBe(500);
});
