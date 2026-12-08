import { useEffect, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { cn } from "@/shared/utils/cn";
import { APP_CONFIG } from "@/shared/constants/config";
import { LOCALE_COOKIE, normalizeLocale } from "@/i18n/config";
import { LOCALE_FLAGS } from "@/shared/constants/locales";
import { useTheme } from "@/shared/hooks/useTheme";
import Modal, { ConfirmModal } from "../Modal";
import BrandMark from "../BrandMark";
import SegmentedControl from "../SegmentedControl";
import LanguageSwitcher from "../LanguageSwitcher";
import ChangelogModal from "../ChangelogModal";
import DonateModal from "../DonateModal";
import NineRemotePromoModal from "../NineRemotePromoModal";
import { NAV_SECTIONS, MEDIA_ITEMS, DEV_ITEMS, isNavActive } from "./nav";
import { logout } from "./useAppStatus";

function currentLocale() {
  if (typeof document === "undefined") return "en";
  const c = document.cookie.split(";").find((x) => x.trim().startsWith(`${LOCALE_COOKIE}=`));
  return normalizeLocale(c ? decodeURIComponent(c.split("=")[1]) : "en");
}

function Tile({ item, active, onNavigate }) {
  return (
    <Link
      to={item.href}
      onClick={onNavigate}
      aria-current={active ? "page" : undefined}
      className={cn(
        "flex flex-col items-start gap-2 rounded-ic-card border p-3 min-h-[84px] transition-colors",
        active ? "border-ic-brand bg-ic-brand-soft text-ic-brand-text" : "border-ic-border bg-ic-surface hover:bg-ic-surface-2 text-ic-ink"
      )}
    >
      <span className={cn("material-symbols-outlined text-[22px]", active ? "" : "text-ic-brand-text")}>{item.icon}</span>
      <span className="text-[13px] font-bold leading-tight">{item.label}</span>
    </Link>
  );
}

function Row({ icon, label, onClick, href, trailing, danger }) {
  const cls = cn(
    "flex w-full items-center gap-3 min-h-12 px-4 text-left text-sm font-semibold transition-colors",
    danger ? "text-ic-danger hover:bg-ic-danger/10" : "text-ic-ink hover:bg-ic-surface-2"
  );
  const body = (
    <>
      <span className={cn("material-symbols-outlined text-[21px]", !danger && "text-ic-muted")}>{icon}</span>
      <span className="flex-1">{label}</span>
      {trailing}
    </>
  );
  if (href) return <a href={href} target="_blank" rel="noreferrer" className={cls}>{body}</a>;
  return <button type="button" onClick={onClick} className={cls}>{body}</button>;
}

function SectionTitle({ children }) {
  return <h3 className="px-1 mb-2 text-xs font-bold uppercase tracking-wider text-ic-muted">{children}</h3>;
}

export default function MenuSheet({ isOpen, onClose, status, update, showNavigation = true }) {
  const { pathname } = useLocation();
  const { theme, setTheme } = useTheme();
  const [langOpen, setLangOpen] = useState(false);
  const [locale, setLocale] = useState("en");
  const [changelogOpen, setChangelogOpen] = useState(false);
  const [donateOpen, setDonateOpen] = useState(false);
  const [remoteOpen, setRemoteOpen] = useState(false);
  const [shutdownOpen, setShutdownOpen] = useState(false);
  const [shuttingDown, setShuttingDown] = useState(false);

  useEffect(() => { if (isOpen) setLocale(currentLocale()); }, [isOpen]);

  const openFromMenu = (setter) => () => { onClose(); setter(true); };
  const devItems = DEV_ITEMS.filter((i) => !i.requiresTranslator || status.enableTranslator);

  const shutdown = async () => {
    setShuttingDown(true);
    try { await fetch("/api/version/shutdown", { method: "POST" }); } catch { /* server going down */ }
    setShuttingDown(false);
    setShutdownOpen(false);
  };

  return (
    <>
      <Modal isOpen={isOpen} onClose={onClose} size="lg" title="Menu" bodyClassName="space-y-6">
        {/* Instance card */}
        <div className="flex items-center gap-3 rounded-ic-card bg-ic-sidebar p-4 text-white">
          <BrandMark className="size-11" />
          <div className="min-w-0 flex-1">
            <p className="font-display font-bold leading-tight">{APP_CONFIG.name}</p>
            <p className="text-xs text-slate-400 font-mono truncate">
              v{APP_CONFIG.version}
              {status.displayName ? ` · ${status.displayName}` : ""}
            </p>
          </div>
          <span className="inline-flex items-center gap-1.5 rounded-sm bg-emerald-400/15 px-2.5 h-6 text-[11px] font-bold text-emerald-300">
            <span className="size-1.5 rounded-full bg-emerald-400" />Local
          </span>
        </div>

        {status.update && (
          <button
            type="button"
            onClick={() => { onClose(); update.open(); }}
            className="flex w-full items-center gap-3 rounded-ic-card border border-ic-warning/30 bg-ic-warning/10 p-4 text-left"
          >
            <span className="material-symbols-outlined text-ic-warning">system_update_alt</span>
            <span className="flex-1 min-w-0">
              <span className="block text-sm font-bold text-ic-ink">v{status.update.latestVersion} available</span>
              <span className="block text-xs text-ic-muted">Tap to see the install command</span>
            </span>
            <span className="material-symbols-outlined text-ic-muted">chevron_right</span>
          </button>
        )}

        {showNavigation && NAV_SECTIONS.map((section) => (
          <section key={section.title}>
            <SectionTitle>{section.title}</SectionTitle>
            <div className="grid grid-cols-2 sm:grid-cols-3 gap-2">
              {section.items.map((item) => (
                <Tile key={item.href} item={item} active={isNavActive(pathname, item.href)} onNavigate={onClose} />
              ))}
            </div>
          </section>
        ))}

        <section>
          <SectionTitle>Media engine</SectionTitle>
          <div className="grid grid-cols-2 sm:grid-cols-3 gap-2">
            {MEDIA_ITEMS.map((item) => (
              <Tile key={item.href} item={item} active={isNavActive(pathname, item.href)} onNavigate={onClose} />
            ))}
          </div>
        </section>

        <section>
          <SectionTitle>Developer</SectionTitle>
          <div className="grid grid-cols-2 sm:grid-cols-3 gap-2">
            {devItems.map((item) => (
              <Tile key={item.href} item={item} active={isNavActive(pathname, item.href)} onNavigate={onClose} />
            ))}
            <Tile item={{ href: "/dashboard/profile", label: "Settings", icon: "settings" }} active={isNavActive(pathname, "/dashboard/profile")} onNavigate={onClose} />
          </div>
        </section>

        <section>
          <SectionTitle>Appearance</SectionTitle>
          <SegmentedControl
            className="w-full [&>button]:flex-1"
            value={theme}
            onChange={setTheme}
            options={[
              { value: "light", label: "Light", icon: "light_mode" },
              { value: "dark", label: "Dark", icon: "dark_mode" },
              { value: "system", label: "Auto", icon: "contrast" },
            ]}
          />
        </section>

        <section className="-mx-5 sm:-mx-6 border-t border-ic-border pt-2">
          <Row icon="language" label="Language" onClick={openFromMenu(setLangOpen)} trailing={<span className="text-base" data-i18n-skip="true">{LOCALE_FLAGS[locale] || "🌐"}</span>} />
          <Row icon="history" label="Change log" onClick={openFromMenu(setChangelogOpen)} />
          <Row icon="computer" label="9Remote" onClick={openFromMenu(setRemoteOpen)} />
          <Row icon="school" label="9English" href="https://9english.net/" trailing={<span className="material-symbols-outlined text-[18px] text-ic-muted">open_in_new</span>} />
          <Row icon="volunteer_activism" label="Donate" onClick={openFromMenu(setDonateOpen)} />
          <Row icon="power_settings_new" label="Shut down server" onClick={openFromMenu(setShutdownOpen)} danger />
          <Row icon="logout" label="Log out" onClick={() => { onClose(); logout(); }} danger />
        </section>

        <p className="text-center text-xs text-ic-muted">
          Based on{" "}
          <a href="https://github.com/decolua/9router" target="_blank" rel="noreferrer" className="font-bold text-ic-brand-text hover:underline">
            9Router
          </a>{" "}
          by decolua · MIT License
        </p>
      </Modal>

      <LanguageSwitcher hideTrigger isOpen={langOpen} onClose={(next) => { setLangOpen(false); if (next) setLocale(next); }} />
      <ChangelogModal isOpen={changelogOpen} onClose={() => setChangelogOpen(false)} />
      <DonateModal isOpen={donateOpen} onClose={() => setDonateOpen(false)} />
      <NineRemotePromoModal isOpen={remoteOpen} onClose={() => setRemoteOpen(false)} />
      <ConfirmModal
        isOpen={shutdownOpen}
        onClose={() => setShutdownOpen(false)}
        onConfirm={shutdown}
        loading={shuttingDown}
        title="Shut down server"
        message="The IrengRouter server stops and this dashboard disconnects until you start it again."
        confirmText="Shut down"
      />
    </>
  );
}
