const js = require("@eslint/js");
const globals = require("globals");
const playwright = require("eslint-plugin-playwright");

module.exports = [
  {
    ignores: ["handlers/static/third-party/**/*.js"],
  },
  js.configs.recommended,
  {
    files: ["**/*.js"],
    languageOptions: {
      ecmaVersion: 2022,
      sourceType: "commonjs",
      globals: {
        ...globals.browser,
        ...globals.node,
      },
    },
    plugins: {
      playwright,
    },
    rules: {
      ...playwright.configs["flat/recommended"].rules,
      // This will produce an error for console.log or console.warn in production
      // and a warning in development console.error will not produce an error or
      // warning https://eslint.org/docs/rules/no-console#options
      "no-console": [
        process.env.NODE_ENV === "production" ? "error" : "warn",
        { allow: ["error"] },
      ],
    },
  },
];
