import { Center, Loader } from '@mantine/core';
import { lazy, Suspense, type ComponentType, type LazyExoticComponent } from 'react';
import { Route, Routes } from 'react-router';
import { RedirectIfAuthed, RequireAuth, RequirePermission } from '../auth/guards';
import { useAuth } from '../auth/useAuth';
import { HomePage } from '../pages/HomePage';
import { LoginPage } from '../pages/LoginPage';
import { SignupPage } from '../pages/SignupPage';
import { ComingSoonPage, ForbiddenPage, NotFoundPage } from '../pages/StatusPages';
import { AppLayout } from './AppLayout';
import { NAV_ITEMS, type NavItem } from './nav';

// Built sections, loaded on first visit. Nav items without an entry show a
// "coming in phase N" notice.
const PAGES: Record<string, LazyExoticComponent<ComponentType>> = {
  '/counter': lazy(() => import('../pages/counter/CounterPage')),
  '/transactions': lazy(() => import('../pages/transactions/TransactionsPage')),
  '/customers': lazy(() => import('../pages/customers/CustomersPage')),
  '/items': lazy(() => import('../pages/items/ItemsPage')),
  '/dashboard': lazy(() => import('../pages/dashboard/DashboardPage')),
  '/reports': lazy(() => import('../pages/reports/ReportsPage')),
};

function SectionRoute({ item }: { item: NavItem }) {
  const { profile } = useAuth();
  // Platform pages are for super admins only; tenant pages are never shown to them.
  if (Boolean(item.platform) !== Boolean(profile?.superAdmin)) return <ForbiddenPage />;
  const Page = PAGES[item.path];
  return (
    <RequirePermission perm={item.perm}>
      {Page ? (
        <Suspense
          fallback={
            <Center py="xl">
              <Loader aria-label="Loading page" />
            </Center>
          }
        >
          <Page />
        </Suspense>
      ) : (
        <ComingSoonPage item={item} />
      )}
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
