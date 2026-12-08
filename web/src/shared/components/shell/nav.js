import { OAUTH_PROVIDERS, APIKEY_PROVIDERS } from "@/shared/constants/config";
import { MEDIA_PROVIDER_KINDS, AI_PROVIDERS, OPENAI_COMPATIBLE_PREFIX, ANTHROPIC_COMPATIBLE_PREFIX } from "@/shared/constants/providers";
import { getProviderIconSrc } from "@/shared/utils/providerIcon";

// Thumb-zone tabs on phones; the first four also lead the desktop rail.
export const PRIMARY_TABS = [
  { href: "/dashboard/endpoint", label: "Endpoint", icon: "api" },
  { href: "/dashboard/providers", label: "Providers", icon: "dns" },
  { href: "/dashboard/combos", label: "Combos", icon: "layers" },
  { href: "/dashboard/usage", label: "Usage", icon: "monitoring" },
];

// Everything reachable from the rail (desktop) and the Menu sheet (phone).
export const NAV_SECTIONS = [
  {
    title: "Routing",
    items: [
      { href: "/dashboard/endpoint", label: "Endpoint & Key", short: "Endpoint", icon: "api" },
      { href: "/dashboard/providers", label: "Providers", short: "Providers", icon: "dns" },
      { href: "/dashboard/combos", label: "Combo & Vision", short: "Combos", icon: "layers" },
    ],
  },
  {
    title: "Insight",
    items: [
      { href: "/dashboard/usage", label: "Usage & Metrics", short: "Usage", icon: "monitoring" },
      { href: "/dashboard/quota", label: "Quota Tracker", short: "Quota", icon: "data_usage" },
      { href: "/dashboard/token-saver", label: "Token Saver", short: "Saver", icon: "savings" },
    ],
  },
  {
    title: "Tools",
    items: [
      { href: "/dashboard/basic-chat", label: "Playground", short: "Chat", icon: "forum" },
      { href: "/dashboard/cloudflare", label: "Cloudflare", icon: "cloud" },
    ],
  },
];

const VISIBLE_MEDIA_KINDS = ["embedding", "image", "video", "tts", "stt"];
export const MEDIA_ITEMS = [
  ...MEDIA_PROVIDER_KINDS.filter((k) => VISIBLE_MEDIA_KINDS.includes(k.id)).map((k) => ({
    href: `/dashboard/media-providers/${k.id}`,
    label: k.label,
    icon: k.icon,
  })),
  { href: "/dashboard/media-providers/web", label: "Web Fetch & Search", icon: "travel_explore" },
];

export const DEV_ITEMS = [
  { href: "/dashboard/console-log", label: "Console Log", icon: "terminal" },
  { href: "/dashboard/translator", label: "Translator", icon: "translate", requiresTranslator: true },
];

export function isNavActive(pathname, href) {
  if (href === "/dashboard/endpoint") return pathname === "/dashboard" || pathname.startsWith("/dashboard/endpoint");
  return pathname === href || pathname.startsWith(`${href}/`);
}

const STATIC_PAGES = [
  ["/dashboard/providers", "Providers", "Connect accounts and API keys that IrengRouter routes to", "dns"],
  ["/dashboard/combos", "Combos", "Group models into one name with ordered fallback", "layers"],
  ["/dashboard/usage", "Usage", "Requests, tokens and cost across every provider", "monitoring"],
  ["/dashboard/quota", "Quota", "Remaining limits per account", "data_usage"],
  ["/dashboard/token-saver", "Token Saver", "Compress prompts and tool output before they leave", "savings"],
  ["/dashboard/basic-chat", "Playground", "Talk to any routed model", "forum"],
  ["/dashboard/cloudflare", "Cloudflare", "Manage domains, DNS records, AI Gateway, and Workers AI", "cloud"],
  ["/dashboard/profile", "Settings", "Security, routing and appearance", "settings"],
  ["/dashboard/translator", "Translator", "Inspect each step of a format translation", "translate"],
  ["/dashboard/console-log", "Console Log", "Live server output", "terminal"],
  ["/dashboard/endpoint", "Endpoint", "Your OpenAI-compatible base URL and keys", "api"],
];

// Title, subtitle and back target for the current route.
export function resolvePage(pathname = "") {
  const mediaDetail = pathname.match(/\/media-providers\/([^/]+)\/([^/]+)$/);
  if (mediaDetail && mediaDetail[1] !== "combo") {
    const [, kindId, providerId] = mediaDetail;
    const kind = MEDIA_PROVIDER_KINDS.find((k) => k.id === kindId);
    return {
      title: AI_PROVIDERS[providerId]?.name || providerId,
      description: kind?.label || kindId,
      image: getProviderIconSrc(providerId),
      back: { href: `/dashboard/media-providers/${kindId}`, label: kind?.label || "Media" },
    };
  }
  const mediaCombo = pathname.match(/\/media-providers\/combo\/([^/]+)$/);
  if (mediaCombo) {
    return { title: "Media combo", description: "Fallback chain for a media kind", icon: "layers", back: { href: "/dashboard/media-providers/web", label: "Media" } };
  }
  if (pathname.endsWith("/media-providers/web")) {
    return { title: "Web Fetch & Search", description: "Providers for URL extraction and web search", icon: "travel_explore" };
  }
  const mediaKind = pathname.match(/\/media-providers\/([^/]+)$/);
  if (mediaKind) {
    const kind = MEDIA_PROVIDER_KINDS.find((k) => k.id === mediaKind[1]);
    return { title: kind?.label || mediaKind[1], description: `Providers for ${kind?.label || mediaKind[1]}`, icon: kind?.icon || "perm_media" };
  }
  const providerDetail = pathname.match(/\/dashboard\/providers\/([^/]+)$/);
  if (providerDetail) {
    const id = providerDetail[1];
    const info = OAUTH_PROVIDERS[id] || APIKEY_PROVIDERS[id] || AI_PROVIDERS[id];
    const compat = id.startsWith(OPENAI_COMPATIBLE_PREFIX) ? "/providers/oai-cc.png" : id.startsWith(ANTHROPIC_COMPATIBLE_PREFIX) ? "/providers/anthropic-m.png" : null;
    return {
      title: info?.name || (compat ? "Custom endpoint" : "Provider"),
      description: "Connections and models",
      image: compat || (info ? getProviderIconSrc(info.id || id) : null),
      back: { href: "/dashboard/providers", label: "Providers" },
    };
  }
  if (pathname === "/dashboard") return { title: "Endpoint", description: "Your OpenAI-compatible base URL and keys", icon: "api" };
  for (const [prefix, title, description, icon] of STATIC_PAGES) {
    if (pathname.startsWith(prefix)) return { title, description, icon };
  }
  return { title: "IrengRouter", description: "", icon: "hub" };
}
