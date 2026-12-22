import type { components } from "@garam/platform-sdk-ts/api";
import { HttpResponse, http } from "msw";

import { API_URL } from "./handlers";
import { problem } from "./problem";
import { server } from "../setup";

type Schemas = components["schemas"];
type CoworkTask = Schemas["CoworkTask"];
type CoworkQuestion = Schemas["CoworkQuestion"];

export const ME = "grn:root/iam/user/alice";
export const me = { id: ME, name: "Alice", bot: false };
export const bob = { id: "grn:root/iam/user/bob", name: "Bob", bot: false };

/**
 * A task as garam answers one, with `over` for what a test is about.
 */
export function coworkTask(
  over: Partial<CoworkTask> & { page: string; title: string },
): CoworkTask {
  return {
    org: "acme",
    orgName: "Acme",
    status: "planned",
    stage: "yours",
    assignee: me,
    requestedBy: bob,
    last: {
      id: `${over.page}-1`,
      move: "assign",
      by: bob,
      at: "2026-01-02T03:04:05Z",
      status: "planned",
    },
    questions: 0,
    moves: ["take"],
    ...over,
  };
}

const open = (tasks: CoworkTask[]) => tasks.filter((t) => t.stage !== "done");

/**
 * The counts garam would give: a self-given one not begun is not
 * counted.
 */
function counts(tasks: CoworkTask[]) {
  const of = (stage: CoworkTask["stage"]) =>
    tasks.filter((t) => t.stage === stage).length;
  return {
    yours: tasks.filter(
      (t) =>
        t.stage === "yours" &&
        !t.later &&
        !(t.requestedBy.id === ME && t.status === "planned"),
    ).length,
    delivered: of("delivered"),
    doing: of("doing"),
    waiting: of("waiting"),
    done: of("done"),
  };
}

/**
 * A server that holds these tasks. What a test changes of the answer is
 * changed in the state handed back, and every request is counted by its
 * method and path.
 */
export function answerTasks(
  tasks: CoworkTask[],
  questions: Record<string, CoworkQuestion[]> = {},
  notices: Schemas["CoworkNotice"][] = [],
) {
  const state = {
    tasks,
    questions,
    notices,
    asked: [] as string[],
    bodies: [] as unknown[],
  };
  const api = `${API_URL}/v1`;
  const at = `${api}/orgs/:org/cowork`;
  const find = (page: unknown) => state.tasks.find((t) => t.page === page);
  const said = async (request: Request) => {
    state.asked.push(`${request.method} ${new URL(request.url).pathname}`);
    if (request.method === "POST" || request.method === "PUT") {
      const body: unknown = await request
        .clone()
        .json()
        .catch(() => undefined);
      if (body !== undefined) state.bodies.push(body);
    }
  };
  server.use(
    http.all(`${api}/*`, async ({ request }) => {
      await said(request);
    }),
    http.get(`${api}/me/cowork/tasks`, () =>
      HttpResponse.json({
        tasks: open(state.tasks),
        counts: counts(state.tasks),
      }),
    ),
    http.get(`${api}/me/cowork/tasks/done`, () =>
      HttpResponse.json({
        tasks: state.tasks.filter((t) => t.stage === "done"),
        counts: counts(state.tasks),
      }),
    ),
    http.get(`${api}/me/cowork/notices`, () =>
      HttpResponse.json({
        notices: state.notices,
        unread: state.notices.filter((n) => !n.read).length,
      }),
    ),
    http.post(
      `${api}/me/cowork/notices/read`,
      () => new HttpResponse(null, { status: 204 }),
    ),
    http.get(`${at}/pages/:page/task`, ({ params }) => {
      const found = find(params.page);
      return found
        ? HttpResponse.json(found)
        : problem(404, "not_found", "no task");
    }),
    http.get(`${at}/pages/:page/questions`, ({ params }) =>
      HttpResponse.json({
        questions: state.questions[String(params.page)] ?? [],
      }),
    ),
    http.put(`${at}/pages/:page/task/later`, ({ params }) => {
      const found = find(params.page)!;
      found.later = "2027-01-02T03:04:05Z";
      return HttpResponse.json(found);
    }),
    http.delete(`${at}/pages/:page/task/later`, ({ params }) => {
      delete find(params.page)!.later;
      return new HttpResponse(null, { status: 204 });
    }),
  );
  return state;
}
