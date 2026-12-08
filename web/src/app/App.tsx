import { Center, Loader } from '@mantine/core';
import { lazy, Suspense, type ComponentType, type LazyExoticComponent } from 'react';
import { Route, Routes } from 'react-router';
import { RedirectIfAuthed, RequireAuth, RequirePermission } from '../auth/guards';
import { useAuth } from '../auth/useAuth';
import { HomePage } from '../pages/HomePage';
import { LoginPage } from '../pages/LoginPage';
import { SignupPage } from '../pages/SignupPage';
import { ForbiddenPage, NotFoundPage } from '../pages/StatusPages';
import { AppLayout } from './AppLayout';
import { NAV_ITEMS, type NavItem } from './nav';

// Every section, loaded on first visit.
const PAGES: Record<string, LazyExoticComponent<ComponentType>> = {
  '/counter': lazy(() => import('../pages/counter/CounterPage')),
  '/transactions': lazy(() => import('../pages/transactions/TransactionsPage')),
  '/customers': lazy(() => import('../pages/customers/CustomersPage')),
  '/items': lazy(() => import('../pages/items/ItemsPage')),
  '/dashboard': lazy(() => import('../pages/dashboard/DashboardPage')),
  '/serving': lazy(() => import('../pages/serving/ServingPage')),
  '/reports': lazy(() => import('../pages/reports/ReportsPage')),
  '/activity': lazy(() => import('../pages/activity/ActivityPage')),
  '/users': lazy(() => import('../pages/users/UsersPage')),
  '/roles': lazy(() => import('../pages/roles/RolesPage')),
  '/settings': lazy(() => import('../pages/settings/SettingsPage')),
  '/platform': lazy(() => import('../pages/platform/PlatformPage')),
};

function SectionRoute({ item }: { item: NavItem }) {
  const { profile } = useAuth();
  // Platform pages are for super admins only; tenant pages are never shown to them.
  if (Boolean(item.platform) !== Boolean(profile?.superAdmin)) return <ForbiddenPage />;
  const Page = PAGES[item.path];
  return (
    <RequirePermission perm={item.perm}>
      <Suspense
        fallback={
          <Center py="xl">
            <Loader aria-label="Loading page" />
          </Center>
        }
      >
        <Page />
      </Suspense>
    </RequirePermission>
  );
}

export function App() {
  return (
    <Routes>
      <Route element={<RedirectIfAuthed />}>
        <Route path="/login" element={<LoginPage />} />
        <Route path="/signup" element={<SignupPage />} />
      </Route>
      <Route element={<RequireAuth />}>
        <Route element={<AppLayout />}>
          <Route index element={<HomePage />} />
          {NAV_ITEMS.map((item) => (
            <Route key={item.path} path={item.path} element={<SectionRoute item={item} />} />
          ))}
          <Route path="*" element={<NotFoundPage />} />
        </Route>
      </Route>
    </Routes>
  );
}
