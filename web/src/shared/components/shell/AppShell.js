import { useEffect, useMemo, useRef, useState } from "react";
import BrandMark from "../BrandMark";
import { Link, useLocation } from "react-router-dom";
import { cn } from "@/shared/utils/cn";
import { translate } from "@/i18n/runtime";
import { useHeaderSearchStore } from "@/store/headerSearchStore";
import { useNotificationStore } from "@/store/notificationStore";
import ProviderIcon from "../ProviderIcon";
import { PRIMARY_TABS, NAV_SECTIONS, isNavActive, resolvePage } from "./nav";
import { useAppStatus } from "./useAppStatus";
import { useUpdateFlow } from "./UpdateFlow";
import MenuSheet from "./MenuSheet";

// Pages that manage their own full-height layout (no page padding / scroll container).
const FULL_BLEED = ["/dashboard/basic-chat"];


/* ---------------------------------------------------------------- desktop rail */
function RailLink({ item, active }) {
  return (
    <Link
      to={item.href}
      aria-current={active ? "page" : undefined}
      title={item.label}
      className={cn(
        "group flex flex-col items-center gap-1 w-full rounded-ic-control px-1 py-1.5 text-[11px] font-bold leading-tight text-center transition-colors",
        active ? "text-white" : "text-slate-400 hover:text-white"
      )}
    >
      <span
        className={cn(
          "grid place-items-center h-8 w-14 rounded-sm transition-colors",
          active ? "bg-ic-brand text-white" : "group-hover:bg-white/10"
        )}
      >
        <span className={cn("material-symbols-outlined text-[21px]", active && "fill-1")}>{item.icon}</span>
      </span>
      <span className="truncate max-w-full">{translate(item.short || item.label)}</span>
    </Link>
  );
}

function DesktopRail({ pathname, onOpenMenu, hasUpdate }) {
  const items = NAV_SECTIONS.flatMap((s) => s.items);
  const menuActive = !items.some((i) => isNavActive(pathname, i.href));
  return (
    <aside className="hidden lg:flex fixed inset-y-0 left-0 z-40 w-[92px] flex-col items-center bg-ic-sidebar py-4">
      <Link to="/dashboard" aria-label="IrengRouter home" className="mb-4">
        <BrandMark className="size-11" />
      </Link>
      <nav aria-label="Main" className="flex-1 w-full overflow-y-auto no-scrollbar px-2 space-y-1">
        {items.map((item) => (
          <RailLink key={item.href} item={item} active={isNavActive(pathname, item.href)} />
        ))}
      </nav>
      <div className="w-full px-2 pt-2 border-t border-white/10">
        <button
          type="button"
          onClick={onOpenMenu}
          className={cn(
            "relative flex flex-col items-center gap-1 w-full rounded-ic-control px-1 py-2 text-[11px] font-bold",
            menuActive ? "text-white" : "text-slate-400 hover:text-white"
          )}
        >
          <span className={cn("grid place-items-center h-8 w-14 rounded-sm", menuActive ? "bg-ic-brand" : "hover:bg-white/10")}>
            <span className="material-symbols-outlined text-[21px]">apps</span>
          </span>
          More
          {hasUpdate && <span className="absolute top-2 right-4 size-2 rounded-full bg-ic-warning" aria-label="Update available" />}
        </button>
      </div>
    </aside>
  );
}

/* ---------------------------------------------------------------- phone tab bar */
function BottomTabs({ pathname, onOpenMenu, menuOpen, hasUpdate }) {
  const onTab = PRIMARY_TABS.some((t) => isNavActive(pathname, t.href));
  return (
    <nav
      aria-label="Main"
      className="lg:hidden fixed inset-x-0 bottom-0 z-40 border-t border-ic-border bg-ic-surface/95 backdrop-blur-md pb-safe"
    >
      <div className="grid grid-cols-5 h-16 max-w-xl mx-auto">
        {PRIMARY_TABS.map((tab) => {
          const active = isNavActive(pathname, tab.href);
          return (
            <Link
              key={tab.href}
              to={tab.href}
              aria-current={active ? "page" : undefined}
              className={cn("flex flex-col items-center justify-center gap-0.5 text-[11px] font-bold", active ? "text-ic-brand-text" : "text-ic-muted")}
            >
              <span className={cn("grid place-items-center h-7 w-12 rounded-sm transition-colors", active && "bg-ic-brand-soft")}>
                <span className={cn("material-symbols-outlined text-[22px]", active && "fill-1")}>{tab.icon}</span>
              </span>
              {translate(tab.label)}
            </Link>
          );
        })}
        <button
          type="button"
          onClick={onOpenMenu}
          aria-expanded={menuOpen}
          className={cn("relative flex flex-col items-center justify-center gap-0.5 text-[11px] font-bold", !onTab || menuOpen ? "text-ic-brand-text" : "text-ic-muted")}
        >
          <span className={cn("grid place-items-center h-7 w-12 rounded-sm", (!onTab || menuOpen) && "bg-ic-brand-soft")}>
            <span className="material-symbols-outlined text-[22px]">apps</span>
          </span>
          {translate("Menu")}
          {hasUpdate && <span className="absolute top-2 right-[calc(50%-18px)] size-2 rounded-full bg-ic-warning" />}
        </button>
      </div>
    </nav>
  );
}

/* ---------------------------------------------------------------- page header */
function HeaderSearch({ compact }) {
  const visible = useHeaderSearchStore((s) => s.visible);
  const query = useHeaderSearchStore((s) => s.query);
  const placeholder = useHeaderSearchStore((s) => s.placeholder);
  const setQuery = useHeaderSearchStore((s) => s.setQuery);
  if (!visible) return null;
  return (
    <div className={cn("relative", compact ? "w-full" : "w-72")}>
      <span className="material-symbols-outlined absolute left-3 top-1/2 -translate-y-1/2 text-[19px] text-ic-muted pointer-events-none">search</span>
      <input
        type="search"
        value={query}
        onChange={(e) => setQuery(e.target.value)}
        placeholder={placeholder}
        aria-label={placeholder || "Search"}
        className="w-full h-11 lg:h-10 pl-10 pr-10 rounded-sm border border-ic-border-strong bg-ic-surface text-base lg:text-sm text-ic-ink placeholder:text-ic-muted focus:outline-none focus:border-ic-brand focus:ring-2 focus:ring-ic-brand/25"
      />
      {query && (
        <button type="button" onClick={() => setQuery("")} aria-label="Clear search" className="absolute right-1.5 top-1/2 -translate-y-1/2 grid place-items-center size-8 rounded-sm text-ic-muted hover:bg-ic-surface-2">
          <span className="material-symbols-outlined text-[18px]">close</span>
        </button>
      )}
    </div>
  );
}

function PageHeader({ page, scrolled }) {
  const searchVisible = useHeaderSearchStore((s) => s.visible);
  const leading = page.image ? (
    <span className="grid place-items-center size-10 lg:size-12 shrink-0 rounded-ic-control border border-ic-border bg-ic-surface overflow-hidden">
      <ProviderIcon src={page.image} alt={page.title} size={28} className="object-contain max-w-[28px] max-h-[28px]" fallbackText={(page.title || "?").slice(0, 2).toUpperCase()} />
    </span>
  ) : null;

  return (
    <header className={cn("sticky top-0 z-30 bg-ic-bg/90 backdrop-blur-md pt-safe transition-shadow", scrolled && "shadow-[0_1px_0_var(--ic-border)]")}>
      {/* Phone: compact bar with back + title */}
      <div className="lg:hidden flex items-center gap-2 h-14 px-2">
        {page.back ? (
          <Link to={page.back.href} aria-label={`Back to ${page.back.label}`} className="grid place-items-center size-11 rounded-ic-control text-ic-ink hover:bg-ic-surface-2">
            <span className="material-symbols-outlined">arrow_back</span>
          </Link>
        ) : (
          <Link to="/dashboard" aria-label="IrengRouter home" className="grid place-items-center size-11"><BrandMark className="size-9" /></Link>
        )}
        {leading && <span className="[&>span]:size-9">{leading}</span>}
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-[17px] font-bold text-ic-ink leading-tight">{translate(page.title)}</h1>
          {page.description && <p className="truncate text-xs text-ic-muted">{translate(page.description)}</p>}
        </div>
      </div>
      {searchVisible && <div className="lg:hidden px-4 pb-3"><HeaderSearch compact /></div>}

      {/* Desktop: editorial title block */}
      <div className="hidden lg:flex items-end gap-6 max-w-7xl mx-auto px-10 pt-8 pb-5">
        <div className="min-w-0 flex-1">
          {page.back && (
            <Link to={page.back.href} className="inline-flex items-center gap-1 mb-2 text-[13px] font-bold text-ic-brand-text hover:underline">
              <span className="material-symbols-outlined text-[18px]">arrow_back</span>
              {translate(page.back.label)}
            </Link>
          )}
          <div className="flex items-center gap-4">
            {leading}
            <div className="min-w-0">
              <h1 className="font-display text-[32px] leading-[40px] font-bold text-ic-ink truncate">{translate(page.title)}</h1>
              {page.description && <p className="text-[15px] text-ic-muted mt-0.5">{translate(page.description)}</p>}
            </div>
          </div>
        </div>
        <HeaderSearch />
      </div>
    </header>
  );
}

/* ---------------------------------------------------------------- toasts */
const TOAST_STYLE = {
  success: ["check_circle", "text-ic-success"],
  error: ["error", "text-ic-danger"],
  warning: ["warning", "text-ic-warning"],
  info: ["info", "text-ic-info"],
};

function Toasts() {
  const notifications = useNotificationStore((s) => s.notifications);
  const remove = useNotificationStore((s) => s.removeNotification);
  return (
    <div className="fixed z-[80] inset-x-3 bottom-[calc(4.5rem+env(safe-area-inset-bottom))] lg:inset-x-auto lg:bottom-auto lg:top-5 lg:right-5 lg:w-96 flex flex-col gap-2 pointer-events-none" aria-live="polite">
      {notifications.map((n) => {
        const [icon, color] = TOAST_STYLE[n.type] || TOAST_STYLE.info;
        return (
          <div key={n.id} className="pointer-events-auto flex items-start gap-3 rounded-ic-card border border-ic-border bg-ic-surface px-4 py-3 shadow-ic-lg pop-in">
            <span className={cn("material-symbols-outlined text-[20px] mt-px", color)}>{icon}</span>
            <div className="min-w-0 flex-1">
              {n.title && <p className="text-sm font-bold text-ic-ink">{n.title}</p>}
              <p className="text-[13px] text-ic-ink-soft whitespace-pre-wrap break-words">{n.message}</p>
            </div>
            {n.dismissible && (
              <button type="button" onClick={() => remove(n.id)} aria-label="Dismiss" className="-mr-1 grid place-items-center size-8 rounded-sm text-ic-muted hover:bg-ic-surface-2">
                <span className="material-symbols-outlined text-[18px]">close</span>
              </button>
            )}
          </div>
        );
      })}
    </div>
  );
}

/* ---------------------------------------------------------------- shell */
export default function AppShell({ children }) {
  const { pathname } = useLocation();
  const page = useMemo(() => resolvePage(pathname), [pathname]);
  const status = useAppStatus();
  const update = useUpdateFlow(status.update);
  const [menuOpen, setMenuOpen] = useState(false);
  const [scrolled, setScrolled] = useState(false);
  const fullBleed = FULL_BLEED.some((p) => pathname.startsWith(p));
  const sentinel = useRef(null);

  useEffect(() => { setMenuOpen(false); window.scrollTo(0, 0); }, [pathname]);

  useEffect(() => {
    const el = sentinel.current;
    if (!el) return undefined;
    const io = new IntersectionObserver(([e]) => setScrolled(!e.isIntersecting));
    io.observe(el);
    return () => io.disconnect();
  }, [fullBleed]);

  return (
    <div className="min-h-dvh bg-ic-bg text-ic-ink lg:pl-[92px]">
      <DesktopRail pathname={pathname} onOpenMenu={() => setMenuOpen(true)} hasUpdate={!!status.update} />

      {fullBleed ? (
        <div className="flex flex-col h-dvh pb-[calc(4rem+env(safe-area-inset-bottom))] lg:pb-0">
          {/* The chat uses the whole window on desktop; phones keep the compact header. */}
          <div className="lg:hidden">
            <PageHeader page={page} scrolled />
          </div>
          <main className="flex-1 min-h-0 flex flex-col">{children}</main>
        </div>
      ) : (
        <>
          <div ref={sentinel} className="h-px" aria-hidden="true" />
          <PageHeader page={page} scrolled={scrolled} />
          <main className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-10 pt-2 lg:pt-1 pb-[calc(6rem+env(safe-area-inset-bottom))] lg:pb-16">
            {children}
          </main>
        </>
      )}

      <BottomTabs pathname={pathname} onOpenMenu={() => setMenuOpen(true)} menuOpen={menuOpen} hasUpdate={!!status.update} />
      <MenuSheet isOpen={menuOpen} onClose={() => setMenuOpen(false)} status={status} update={update} />
      {update.ui}
      <Toasts />
    </div>
  );
}
