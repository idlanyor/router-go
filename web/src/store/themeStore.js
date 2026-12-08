import { create } from "zustand";
import { persist } from "zustand/middleware";
import { THEME_CONFIG } from "@/shared/constants/config";

// IrengCloud ships one visual style; only the light/dark/system mode is user-selectable.
const useThemeStore = create(
  persist(
    (set, get) => ({
      theme: THEME_CONFIG.defaultTheme,

      setTheme: (theme) => {
        set({ theme });
        applyAppearance({ theme });
      },

      toggleTheme: () => {
        const newTheme = get().theme === "dark" ? "light" : "dark";
        set({ theme: newTheme });
        applyAppearance({ theme: newTheme });
      },

      initTheme: () => applyAppearance({ theme: get().theme }),
    }),
    { name: THEME_CONFIG.storageKey, partialize: (s) => ({ theme: s.theme }) }
  )
);

export function applyAppearance({ theme = "system" }) {
  if (typeof window === "undefined") return;
  const root = document.documentElement;
  const prefersDark = window.matchMedia("(prefers-color-scheme: dark)").matches;
  const dark = theme === "dark" || (theme === "system" && prefersDark);
  root.classList.toggle("dark", dark);
  // Drop overrides written by the old accent/ui-style system.
  root.removeAttribute("data-ui-style");
  for (const k of ["50", "100", "200", "300", "400", "500", "600", "700", "800", "900"]) root.style.removeProperty(`--color-brand-${k}`);
  for (const k of ["--color-primary", "--color-primary-hover", "--color-accent", "--color-primary-rgb", "--color-primary-text"]) root.style.removeProperty(k);
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.setAttribute("content", dark ? "#020617" : "#f8fafc");
}

export default useThemeStore;
