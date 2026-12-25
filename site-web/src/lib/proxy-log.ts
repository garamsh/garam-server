/** What Next.js begins the line of a request it could not proxy with. */
const FAILED = "Failed to proxy ";

/** What stands for the rest of a path that no route has. */
const REST = "…";

const isParameter = (segment: string) => /^\{.*\}$/.test(segment);

/**
 * The route of `templates` that `path` is of, such as
 * `/v1/orgs/{org}`, the one with the fewest parameters where several
 * are. For a path of none it is the words the path shares with a route
 * before that route's first parameter. Nothing a caller chose is in it.
 */
export function routeOf(path: string, templates: readonly string[]): string {
  const sent = path.split("/");
  let route: string[] | undefined;
  let shared: string[] = [];
  for (const template of templates) {
    const parts = template.split("/");
    let known = 0;
    while (
      known < parts.length &&
      known < sent.length &&
      parts[known] === sent[known]
    ) {
      known += 1;
    }
    if (known > shared.length) shared = parts.slice(0, known);
    if (
      parts.length === sent.length &&
      parts.every((part, i) => part === sent[i] || isParameter(part)) &&
      (!route ||
        parts.filter(isParameter).length < route.filter(isParameter).length)
    ) {
      route = parts;
    }
  }
  return route ? route.join("/") : [...shared, REST].join("/");
}

/**
 * What a failure is, without its own sentence, which other code wrote:
 * the code of a connection's, such as `ECONNREFUSED`, or its name.
 */
function kindOf(error: unknown): string {
  if (!(error instanceof Error)) return "unknown";
  return "code" in error && typeof error.code === "string"
    ? error.code
    : error.name;
}

/**
 * Has the console's lines of requests that could not be proxied name
 * the route alone. Next.js writes the whole address there, and an
 * address may hold what only its caller should have. `backend` is what
 * the addresses begin with.
 */
export function logRoutesOfFailedProxies(
  backend: string,
  templates: readonly string[],
  log: Pick<Console, "error"> = console,
): void {
  const base = new URL(backend).pathname.replace(/\/$/, "");
  const write = log.error;
  log.error = (...line: unknown[]) => {
    const [first, error] = line;
    if (typeof first !== "string" || !first.startsWith(FAILED)) {
      write.apply(log, line);
      return;
    }
    const address = first.slice(FAILED.length);
    const path = URL.canParse(address) ? new URL(address).pathname : "";
    const route = routeOf(
      path.startsWith(`${base}/`) ? path.slice(base.length) : "",
      templates,
    );
    write.call(log, `${FAILED}/api${route}: ${kindOf(error)}`);
  };
}
