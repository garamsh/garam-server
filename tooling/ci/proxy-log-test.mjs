// proxy-log-test.mjs <app>: starts the built app with no backend to
// reach, sends it requests with a marked word wherever a caller may put
// one, and fails unless the app logs each by its route alone.
import { spawn } from "node:child_process";
import { once } from "node:events";
import { request } from "node:http";
import { createServer } from "node:net";
import { fileURLToPath } from "node:url";

const app = process.argv[2];
const MARK = "markedword";
const WITHIN_MS = 30_000;

/** Listens on a free port and answers it, with how to stop. */
async function listen(onConnection) {
  const server = createServer(onConnection).listen(0, "127.0.0.1");
  await once(server, "listening");
  return { port: server.address().port, server };
}

async function closedPort() {
  const { port, server } = await listen();
  server.close();
  await once(server, "close");
  return port;
}

/** Sends one request and answers its status, or null where it broke. */
function send(port, method, path, headers = {}) {
  return new Promise((resolve) => {
    const req = request(
      { host: "127.0.0.1", port, method, path, headers },
      (res) => {
        res.resume();
        res.on("end", () => resolve(res.statusCode));
      },
    );
    req.on("error", () => resolve(null));
    req.end(method === "GET" ? undefined : MARK);
  });
}

/** Starts the app on `backend` and answers its output while `run` ran. */
async function outputOf(backend, run) {
  const port = await closedPort();
  let output = "";
  const server = spawn(
    process.execPath,
    [`.next/standalone/${app}/server.js`],
    {
      cwd: fileURLToPath(new URL(`../../${app}/`, import.meta.url)),
      env: {
        PATH: process.env.PATH,
        NODE_ENV: "production",
        HOSTNAME: "127.0.0.1",
        PORT: String(port),
        GARAM_API_URL: `http://127.0.0.1:${backend}`,
        GARAM_SITE_URL: "http://garam.localhost:3001",
        GARAM_CONSOLE_URL: "http://console.garam.localhost:3000",
      },
    },
  );
  const exited = once(server, "exit");
  for (const stream of [server.stdout, server.stderr]) {
    stream.setEncoding("utf8").on("data", (text) => (output += text));
  }
  const until = async (done, what) => {
    const end = Date.now() + WITHIN_MS;
    while (!(await done())) {
      if (Date.now() > end) throw new Error(`${what}\n${output}`);
      await new Promise((resolve) => setTimeout(resolve, 50));
    }
  };
  try {
    await until(
      async () => (await send(port, "GET", "/healthz")) === 200,
      `${app} did not start`,
    );
    await run(port, (count) =>
      until(
        () => output.split("Failed to proxy ").length > count,
        `${app} did not log ${count} requests`,
      ),
    );
  } finally {
    server.kill("SIGTERM");
    await exited;
  }
  return output;
}

const REFUSED = [
  ["GET", `/api/v1/orgs/${MARK}`, "/api/v1/orgs/{org}"],
  ["POST", `/api/v1/orgs/${MARK}?${MARK}=${MARK}`, "/api/v1/orgs/{org}"],
  ["PUT", `/api/v1/orgs/${MARK}/${MARK}`, "/api/v1/orgs/…"],
  ["GET", `/api/v1/${MARK}`, "/api/v1/…"],
  ["GET", `/api/${MARK}/${MARK}?x=${MARK}`, "/api/…"],
  ["GET", `/api/v1/orgs/%${MARK}`, "/api/v1/orgs/{org}"],
];
// A webhook's identifier, in the address its sender posts to.
const WEBHOOK = `/api/v1/webhooks/${MARK}`;
const headers = { Authorization: MARK, Cookie: `x=${MARK}` };

const refused = await outputOf(await closedPort(), async (port, logged) => {
  for (const [method, path] of REFUSED) await send(port, method, path, headers);
  await send(port, "POST", WEBHOOK, headers);
  await send(port, "GET", `${WEBHOOK}/x`, headers);
  await logged(REFUSED.length + 2);
});
// A backend that ends a connection it took.
const { port: backend, server } = await listen((socket) => socket.destroy());
const reset = await outputOf(backend, async (port, logged) => {
  await send(port, "GET", REFUSED[0][1], headers);
  await logged(1);
});
server.close();

const lines = [
  ...REFUSED.map(([, , route]) => [refused, `${route}: ECONNREFUSED`]),
  [reset, `${REFUSED[0][2]}: ECONNRESET`],
];
const missing = lines.filter(
  ([output, line]) => !output.includes(`Failed to proxy ${line}\n`),
);
const marked = [refused, reset].filter((output) => output.includes(MARK));
if (missing.length > 0 || marked.length > 0) {
  console.error(refused, reset);
  for (const [, line] of missing) console.error(`not logged: ${line}`);
  if (marked.length > 0) console.error("the log holds what a caller sent");
  process.exit(1);
}
console.log(`proxy-log: ${app} logged ${lines.length} failures by route`);
