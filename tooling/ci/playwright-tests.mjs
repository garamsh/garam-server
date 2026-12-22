// Prints the tests a Playwright JSON report names, one a line, but for
// those that skipped themselves: what a shard ran, from its report, or
// what the suite declares, from `playwright test --list`.
//
// Usage: node tooling/ci/playwright-tests.mjs <report.json>

import { readFileSync } from "node:fs";

const report = JSON.parse(readFileSync(process.argv[2], "utf8"));

function* tests(suite, titles) {
  for (const spec of suite.specs ?? []) {
    for (const test of spec.tests) {
      if (test.status === "skipped" && test.results.length > 0) continue;
      const name = [`[${test.projectName}]`, spec.file, ...titles, spec.title];
      yield name.join(" › ").replaceAll("\n", " ");
    }
  }
  for (const inner of suite.suites ?? []) {
    yield* tests(inner, inner.title ? [...titles, inner.title] : titles);
  }
}

for (const file of report.suites) {
  for (const name of tests(file, [])) console.log(name);
}
