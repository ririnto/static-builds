import { defineConfig } from "oxlint";
import core from "ultracite/oxlint/core";

/**
 * Configure contributor lint checks.
 */
export default defineConfig({
  env: core.env,
  extends: [core],
  jsPlugins: [
    {
      name: "style-blank-lines",
      specifier: "./plugins/no-blank-lines-in-functions.ts"
    },
    {
      name: "style-spacing",
      specifier: "./plugins/sibling-test-spacing.ts"
    }
  ],
  options: { typeAware: true, typeCheck: true },
  rules: {
    "no-continue": "error",
    "no-void": "error",
    "oxc/no-accumulating-spread": "deny",
    "style-blank-lines/no-blank-lines-in-functions": "deny",
    "style-spacing/sibling-test-spacing": "deny",
    "typescript/no-floating-promises": "error"
  }
});
