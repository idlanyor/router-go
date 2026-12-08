import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { transformSync } from "@babel/core";
import { resolve } from "path";

const apiTarget = process.env.API_TARGET || "http://127.0.0.1:20132";

export default defineConfig({
  define: {
    "process.env": {},
  },
  publicDir: resolve(import.meta.dirname, "./public"),
  plugins: [
    {
      name: "transform-js-jsx",
      enforce: "pre",
      transform(code, id) {
        if (id.includes("/src/") && id.endsWith(".js") && !id.includes("node_modules")) {
          const result = transformSync(code, {
            filename: id,
            presets: [["@babel/preset-react", { runtime: "automatic" }]],
            babelrc: false,
            configFile: false,
          });
          return {
            code: result.code,
            map: result.map,
          };
        }
      },
    },
    react(),
    tailwindcss(),
  ],
  resolve: {
    dedupe: ["react", "react-dom"],
    alias: {
      "react": resolve(import.meta.dirname, "./node_modules/react"),
      "react-dom": resolve(import.meta.dirname, "./node_modules/react-dom"),
      "@": resolve(import.meta.dirname, "./src"),
      "open-sse": resolve(import.meta.dirname, "./src/open-sse"),
      "os": resolve(import.meta.dirname, "./src/compat/node-os.js"),
      "node:os": resolve(import.meta.dirname, "./src/compat/node-os.js"),
    },
  },
  server: {
    // API_TARGET overrides the local Go gateway for frontend development.
    proxy: {
      "/api": { target: apiTarget, changeOrigin: false },
      "/v1": { target: apiTarget, changeOrigin: false },
    },
  },
});
