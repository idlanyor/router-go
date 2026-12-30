import React, { Suspense } from "react";
import { BrowserRouter, Routes, Route, Navigate } from "react-router-dom";
import { ThemeProvider } from "@/shared/components/ThemeProvider";
import { RuntimeI18nProvider } from "@/i18n/RuntimeI18nProvider";
import { DashboardLayout } from "@/shared/components";
import LoginPage from "@/pages/login/LoginPage";
import PublicQuotaPage from "@/pages/quota/PublicQuotaPage";
import CallbackPage from "@/pages/callback/CallbackPage";
import EndpointPage from "@/pages/dashboard/endpoint/EndpointPage";
import ProvidersPage from "@/pages/dashboard/providers/ProvidersPage";
import ProviderDetailPage from "@/pages/dashboard/providers/detail/ProviderDetailPage";
import CombosPage from "@/pages/dashboard/combos/CombosPage";
import UsagePage from "@/pages/dashboard/usage/UsagePage";
import QuotaPage from "@/pages/dashboard/quota/QuotaPage";
import TokenSaverPage from "@/pages/dashboard/token-saver/TokenSaverPage";
import MediaProviderKindPage from "@/pages/dashboard/media-providers/kind/MediaProviderKindPage";
import MediaProviderDetailPage from "@/pages/dashboard/media-providers/kind/detail/MediaProviderDetailPage";
import MediaWebPage from "@/pages/dashboard/media-providers/web/MediaWebPage";
import MediaComboDetailPage from "@/pages/dashboard/media-providers/combo/detail/MediaComboDetailPage";
import BasicChatPage from "@/pages/dashboard/basic-chat/BasicChatPage";
import CloudflarePage from "@/pages/dashboard/cloudflare/CloudflarePage";
import ConsoleLogPage from "@/pages/dashboard/console-log/ConsoleLogPage";
import TranslatorPage from "@/pages/dashboard/translator/TranslatorPage";
import ProfilePage from "@/pages/dashboard/profile/ProfilePage";

function ProtectedRoute({ children }) {
  const [authChecked, setAuthChecked] = React.useState(false);
  const [allowed, setAllowed] = React.useState(false);

  React.useEffect(() => {
    let cancelled = false;
    async function check() {
      try {
        const res = await fetch("/api/auth/status");
        if (!res.ok) {
          if (!cancelled) {
            setAllowed(false);
            setAuthChecked(true);
          }
          return;
        }
        const data = await res.json();
        if (!cancelled) {
          if (data.requireLogin === false || data.authenticated === true) {
            setAllowed(true);
          } else {
            setAllowed(false);
          }
          setAuthChecked(true);
        }
      } catch {
        if (!cancelled) {
          setAllowed(false);
          setAuthChecked(true);
        }
      }
    }
    check();
    return () => {
      cancelled = true;
    };
  }, []);

  if (!authChecked) {
    return (
      <div className="flex h-screen w-full items-center justify-center bg-bg text-text-muted">
        <div className="flex flex-col items-center gap-3">
          <div className="inline-block animate-spin rounded-full h-8 w-8 border-b-2 border-primary" />
          <p className="text-sm font-medium">Checking authorization...</p>
        </div>
      </div>
    );
  }

  if (!allowed) {
    return <Navigate to="/login" replace />;
  }

  return children;
}

function RootDashboardLayout({ children }) {
  return (
    <ProtectedRoute>
      <DashboardLayout>{children}</DashboardLayout>
    </ProtectedRoute>
  );
}

export function App() {
  return (
    <BrowserRouter>
      <ThemeProvider>
        <RuntimeI18nProvider>
          <Suspense fallback={<div className="flex h-screen w-full items-center justify-center bg-bg text-text-muted">Loading IrengRouter…</div>}>
            <Routes>
              {/* Login */}
              <Route path="/login" element={<LoginPage />} />
              {/* Quota without a login; the API behind it leaves out account names */}
              <Route path="/quota" element={<PublicQuotaPage />} />
              {/* OAuth popup redirect target: relays code/state back to the opener */}
              <Route path="/callback" element={<CallbackPage />} />

              {/* Dashboard pages (inside DashboardLayout) */}
              <Route
                path="/dashboard"
                element={
                  <RootDashboardLayout>
                    <EndpointPage machineId="local" />
                  </RootDashboardLayout>
                }
              />
              <Route
                path="/dashboard/endpoint"
                element={
                  <RootDashboardLayout>
                    <EndpointPage machineId="local" />
                  </RootDashboardLayout>
                }
              />
              <Route
                path="/dashboard/providers"
                element={
                  <RootDashboardLayout>
                    <ProvidersPage />
                  </RootDashboardLayout>
                }
              />
              <Route
                path="/dashboard/providers/:id"
                element={
                  <RootDashboardLayout>
                    <ProviderDetailPage />
                  </RootDashboardLayout>
                }
              />
              <Route
                path="/dashboard/combos"
                element={
                  <RootDashboardLayout>
                    <CombosPage />
                  </RootDashboardLayout>
                }
              />
              <Route
                path="/dashboard/usage"
                element={
                  <RootDashboardLayout>
                    <UsagePage />
                  </RootDashboardLayout>
                }
              />
              <Route
                path="/dashboard/quota"
                element={
                  <RootDashboardLayout>
                    <QuotaPage />
                  </RootDashboardLayout>
                }
              />
              <Route
                path="/dashboard/token-saver"
                element={
                  <RootDashboardLayout>
                    <TokenSaverPage />
                  </RootDashboardLayout>
                }
              />

              <Route
                path="/dashboard/cloudflare"
                element={
                  <RootDashboardLayout>
                    <CloudflarePage />
                  </RootDashboardLayout>
                }
              />

              {/* Media Providers Routes */}
              <Route
                path="/dashboard/media-providers/web"
                element={
                  <RootDashboardLayout>
                    <MediaWebPage />
                  </RootDashboardLayout>
                }
              />
              <Route
                path="/dashboard/media-providers/combo/:id"
                element={
                  <RootDashboardLayout>
                    <MediaComboDetailPage />
                  </RootDashboardLayout>
                }
              />
              <Route
                path="/dashboard/media-providers/:kind"
                element={
                  <RootDashboardLayout>
                    <MediaProviderKindPage />
                  </RootDashboardLayout>
                }
              />
              <Route
                path="/dashboard/media-providers/:kind/:id"
                element={
                  <RootDashboardLayout>
                    <MediaProviderDetailPage />
                  </RootDashboardLayout>
                }
              />

              {/* Remaining Dashboard Tools */}
              <Route
                path="/dashboard/basic-chat"
                element={
                  <RootDashboardLayout>
                    <BasicChatPage />
                  </RootDashboardLayout>
                }
              />
              <Route
                path="/dashboard/console-log"
                element={
                  <RootDashboardLayout>
                    <ConsoleLogPage />
                  </RootDashboardLayout>
                }
              />
              <Route
                path="/dashboard/translator"
                element={
                  <RootDashboardLayout>
                    <TranslatorPage />
                  </RootDashboardLayout>
                }
              />
              <Route
                path="/dashboard/profile"
                element={
                  <RootDashboardLayout>
                    <ProfilePage />
                  </RootDashboardLayout>
                }
              />

              {/* Fallback */}
              <Route path="/" element={<Navigate to="/dashboard" replace />} />
              <Route path="*" element={<Navigate to="/dashboard" replace />} />
            </Routes>
          </Suspense>
        </RuntimeI18nProvider>
      </ThemeProvider>
    </BrowserRouter>
  );
}
