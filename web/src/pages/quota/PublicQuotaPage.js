import { useCallback, useEffect, useState } from "react";
import BrandMark from "@/shared/components/BrandMark";
import ProviderIcon from "@/shared/components/ProviderIcon";
import ThemeToggle from "@/shared/components/ThemeToggle";
import LanguageSwitcher from "@/shared/components/LanguageSwitcher";
import { cn } from "@/shared/utils/cn";
import { formatResetTime } from "../dashboard/usage/components/ProviderLimits/utils";

const REFRESH_MS = 60000;

function tone(remaining) {
  if (remaining > 70) return { bar: "bg-ic-success", text: "text-ic-success" };
  if (remaining >= 30) return { bar: "bg-ic-warning", text: "text-ic-warning" };
  return { bar: "bg-ic-danger", text: "text-ic-danger" };
}

function LimitRow({ limit }) {
  const remaining = Math.round(limit.remaining);
  const colors = tone(remaining);
  const countdown = formatResetTime(limit.resetAt);
  return (
    <li>
      <div className="flex items-baseline justify-between gap-3">
        <span className="min-w-0 truncate text-sm font-semibold text-ic-ink first-letter:uppercase">{limit.name}</span>
        <span className={cn("shrink-0 font-mono text-sm font-bold", colors.text)}>
          <span>{`${remaining}%`}</span> <span>left</span>
        </span>
      </div>
      <div
        className="mt-1.5 h-2 overflow-hidden rounded-full bg-ic-surface-3"
        role="progressbar"
        aria-label={limit.name}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={remaining}
      >
        <div className={cn("h-full rounded-full", colors.bar)} style={{ width: `${remaining}%` }} />
      </div>
      {countdown !== "-" && (
        <p className="mt-1 text-xs text-ic-muted" title={new Date(limit.resetAt).toLocaleString()}>
          <span>Resets in</span> <span className="font-mono">{countdown}</span>
        </p>
      )}
    </li>
  );
}

function AccountCard({ account }) {
  return (
    <section className="rounded-ic-tile border border-ic-border bg-ic-surface p-5">
      <header className="mb-4 flex items-center gap-3">
        <ProviderIcon providerId={account.provider} alt="" size={32} fallbackText={account.label.charAt(0)} />
        <div className="min-w-0">
          <h2 className="text-base font-bold text-ic-ink">{account.label}</h2>
          {account.checkedAt && (
            <p className="text-xs text-ic-muted">
              <span>Checked at</span>{" "}
              <time dateTime={account.checkedAt}>
                {new Date(account.checkedAt).toLocaleString([], { dateStyle: "medium", timeStyle: "short" })}
              </time>
            </p>
          )}
        </div>
      </header>
      {account.limits.length > 0 ? (
        <ul className="flex flex-col gap-4">
          {account.limits.map((limit) => <LimitRow key={limit.name} limit={limit} />)}
        </ul>
      ) : (
        <p className="text-sm text-ic-muted">
          {account.checkedAt ? "No limits to show." : "Quota is unavailable right now."}
        </p>
      )}
    </section>
  );
}

export default function PublicQuotaPage() {
  const [accounts, setAccounts] = useState(null);
  const [failed, setFailed] = useState(false);

  const load = useCallback(async () => {
    try {
      const response = await fetch("/api/public/quota");
      if (!response.ok) throw new Error(`status ${response.status}`);
      setAccounts((await response.json()).accounts);
      setFailed(false);
    } catch {
      setFailed(true);
    }
  }, []);

  useEffect(() => {
    load();
    const id = setInterval(() => {
      if (!document.hidden) load();
    }, REFRESH_MS);
    return () => clearInterval(id);
  }, [load]);

  return (
    <div className="min-h-dvh bg-ic-bg text-ic-ink">
      <header className="border-b border-ic-border bg-ic-surface pt-safe">
        <div className="mx-auto flex max-w-5xl items-center gap-3 px-4 py-3">
          <BrandMark className="size-9" />
          <span className="font-display text-lg font-bold">IrengRouter</span>
          <LanguageSwitcher className="ml-auto" />
          <ThemeToggle variant="ghost" />
        </div>
      </header>
      <main className="mx-auto max-w-5xl px-4 py-8">
        <h1 className="text-2xl font-bold">Quota</h1>
        <p className="mt-1 mb-6 text-sm text-ic-muted">Remaining limits per account</p>
        {failed && (
          <p role="alert" className="mb-4 text-sm text-ic-danger">Could not load the latest quota. Retrying every minute.</p>
        )}
        {accounts === null && !failed && <p className="text-sm text-ic-muted">Loading...</p>}
        {accounts?.length === 0 && <p className="text-sm text-ic-muted">No active accounts.</p>}
        {accounts?.length > 0 && (
          <div className="grid items-start gap-4 md:grid-cols-2">
            {accounts.map((account) => <AccountCard key={account.label} account={account} />)}
          </div>
        )}
      </main>
    </div>
  );
}
