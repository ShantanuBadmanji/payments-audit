import { Route, Routes } from 'react-router';
import { RedirectIfAuthed, RequireAuth, RequirePermission } from '../auth/guards';
import { useAuth } from '../auth/useAuth';
import { HomePage } from '../pages/HomePage';
import { LoginPage } from '../pages/LoginPage';
import { SignupPage } from '../pages/SignupPage';
import { ComingSoonPage, ForbiddenPage, NotFoundPage } from '../pages/StatusPages';
import { AppLayout } from './AppLayout';
import { NAV_ITEMS, type NavItem } from './nav';

function SectionRoute({ item }: { item: NavItem }) {
  const { profile } = useAuth();
  // Platform pages are for super admins only; tenant pages are never shown to them.
  if (Boolean(item.platform) !== Boolean(profile?.superAdmin)) return <ForbiddenPage />;
  return (
    <RequirePermission perm={item.perm}>
      <ComingSoonPage item={item} />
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
