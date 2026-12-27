import { defineConfig, globalIgnores } from "eslint/config";
import nextVitals from "eslint-config-next/core-web-vitals";
import nextTs from "eslint-config-next/typescript";

const eslintConfig = defineConfig([
  ...nextVitals,
  ...nextTs,
  {
    name: "garam/no-next",
    // This app is static files with no Next.js in it.
    rules: { "@next/next/no-html-link-for-pages": "off" },
  },
  globalIgnores(["dist/**"]),
]);

export default eslintConfig;
