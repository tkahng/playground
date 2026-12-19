import { defineConfig, mergeConfig } from "vitest/config";
import viteConfig from "./vite.config";

// Dates on screen use the local time zone, so fix it for the tests.
process.env.TZ = "UTC";

export default mergeConfig(
  viteConfig,
  defineConfig({
    test: {
      environment: "jsdom",
      setupFiles: ["./src/test/setup.ts"],
      globals: true,
      css: false,
    },
  })
);
