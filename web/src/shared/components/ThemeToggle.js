import { useTheme } from "@/shared/hooks/useTheme";
import { IconButton } from "./Button";

export default function ThemeToggle({ className, variant = "outline" }) {
  const { isDark, toggleTheme } = useTheme();
  const label = `Switch to ${isDark ? "light" : "dark"} mode`;
  return <IconButton icon={isDark ? "light_mode" : "dark_mode"} label={label} onClick={toggleTheme} variant={variant} className={className} />;
}
