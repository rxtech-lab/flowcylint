import { defineConfig } from "@playwright/test";

const baseURL = "http://127.0.0.1:8934";
export default defineConfig({
  testDir: "./test",
  testMatch: "**/*.spec.ts",
  outputDir: process.env.PLAYWRIGHT_OUTPUT_DIR ?? "test-results",
  use: {
    baseURL,
    viewport: { width: 1390, height: 988 },
    launchOptions: { executablePath: process.env.CHROMIUM_PATH },
  },
  webServer: {
    command: "wrangler dev --port 8934 --local",
    url: baseURL + "/api/rules",
    timeout: 45000,
  },
});
