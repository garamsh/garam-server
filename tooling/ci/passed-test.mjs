// Checks which of a commit's runs tooling/ci/passed.mjs counts, against a
// server here that answers in the shape of GitHub's two lists.
//
// Usage: node --test tooling/ci/passed-test.mjs, from the repository root.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import process from "node:process";
import { after, before, test } from "node:test";

const sha = "1".repeat(40);
const other = "2".repeat(40);
const step = "every module is selected";
const devQueue = `gh-readonly-queue/dev/pr-1-${other}`;

let answers;
let api;
const server = createServer((request, response) => {
  const path = new URL(request.url, "http://here").pathname.replace(
    "/repos/o/r/actions/",
    "",
  );
  response.statusCode = path in answers ? 200 : 500;
  response.end(JSON.stringify(answers[path] ?? {}));
});
before(async () => {
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  api = `http://127.0.0.1:${server.address().port}`;
});
after(() => server.close());

// The one run GitHub lists, still in progress as it is when the queue
// merges on `ci-ok`.
function listed({
  event,
  branch,
  gate = "success",
  whole = "success",
  head = sha,
}) {
  return {
    "workflows/ci.yml/runs": {
      workflow_runs: [
        {
          id: 7,
          event,
          head_branch: branch,
          head_sha: head,
          status: "in_progress",
          conclusion: null,
        },
      ],
    },
    "runs/7/jobs": {
      jobs: [
        {
          name: "changes",
          conclusion: "success",
          steps: [{ name: step, conclusion: whole }],
        },
        { name: "ci-ok", conclusion: gate, steps: [] },
      ],
    },
  };
}

function ask(...args) {
  const env = {
    ...process.env,
    GITHUB_API_URL: api,
    GITHUB_REPOSITORY: "o/r",
    GH_TOKEN: "t",
  };
  return new Promise((resolve) => {
    execFile(
      process.execPath,
      ["tooling/ci/passed.mjs", ...args],
      { env },
      (error) => resolve(error ? error.code : 0),
    );
  });
}

const cases = [
  [
    "dev's queue, every module",
    { event: "merge_group", branch: devQueue },
    0,
    0,
  ],
  [
    "dev's queue, documents alone",
    { event: "merge_group", branch: devQueue, whole: "skipped" },
    0,
    1,
  ],
  ...["failure", "cancelled", "skipped", null].map((gate) => [
    `dev's queue, ci-ok ${gate}`,
    { event: "merge_group", branch: devQueue, gate },
    1,
    1,
  ]),
  ...["goal/x/pr-1", "main/pr-1", "dev2/pr-1"].map((branch) => [
    `the queue run of ${branch}`,
    { event: "merge_group", branch: `gh-readonly-queue/${branch}` },
    1,
    1,
  ]),
  [
    "another commit's run",
    { event: "merge_group", branch: devQueue, head: other },
    1,
    1,
  ],
  ["a push to dev, every module", { event: "push", branch: "dev" }, 1, 0],
  [
    "a push to dev the queue had passed",
    { event: "push", branch: "dev", gate: "skipped", whole: "skipped" },
    1,
    1,
  ],
  ["a push to another branch", { event: "push", branch: "goal/x" }, 1, 1],
  ["a run by hand", { event: "workflow_dispatch", branch: "v1.0.0" }, 1, 0],
  ["a pull request's run", { event: "pull_request", branch: "dev" }, 1, 1],
];
for (const [name, run, queue, whole] of cases) {
  test(name, async () => {
    answers = listed(run);
    assert.deepEqual(
      [await ask("queue", sha), await ask("whole", sha)],
      [queue, whole],
    );
  });
}

test("a pass behind a run that failed counts", async () => {
  answers = listed({ event: "merge_group", branch: devQueue });
  answers["workflows/ci.yml/runs"].workflow_runs.unshift({
    id: 8,
    event: "workflow_dispatch",
    head_branch: "dev",
    head_sha: sha,
  });
  answers["runs/8/jobs"] = { jobs: [{ name: "ci-ok", conclusion: "failure" }] };
  assert.equal(await ask("whole", sha), 0);
});

test("no run, and no answer from GitHub", async () => {
  answers = { "workflows/ci.yml/runs": { workflow_runs: [] } };
  assert.deepEqual([await ask("queue", sha), await ask("whole", sha)], [1, 1]);
  answers = {};
  assert.deepEqual([await ask("queue", sha), await ask("whole", sha)], [1, 1]);
});

test("a branch is no commit, and no other question is answered", async () => {
  assert.deepEqual(
    [await ask("whole", "dev"), await ask("toString", sha), await ask()],
    [2, 2, 2],
  );
});

// One renamed in either file alone would have every release refused.
test("ci.yml has the step that is looked for", () => {
  assert.match(
    readFileSync(".github/workflows/ci.yml", "utf8"),
    new RegExp(`^ +- name: ${step}$`, "m"),
  );
  assert.ok(
    readFileSync("tooling/ci/passed.mjs", "utf8").includes(`"${step}"`),
  );
});
