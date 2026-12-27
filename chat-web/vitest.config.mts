import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    include: ["src/**/*.test.{ts,tsx}"],
    maxWorkers: 3,
    // The package is TypeScript source, which Node does not run from
    // node_modules.
    server: { deps: { inline: ["@garam/remote-ts"] } },
  },
});
