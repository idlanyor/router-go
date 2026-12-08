// Barrel: PROVIDERS now built from providers/registry (transport co-located with models)
export { PROVIDERS, PROVIDER_OAUTH } from "../providers/index.js";

// Fallback transport for custom OpenAI-compatible nodes (no registry entry of their own).
export const OPENAI_COMPAT_FALLBACK = Object.freeze({
  format: "openai",
  baseUrl: "https://api.openai.com/v1/chat/completions",
});
