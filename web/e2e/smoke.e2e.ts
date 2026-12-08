import { expect, test, type Page } from '@playwright/test';

// One working day against the production build: sign up, set up the menu,
// sell, serve, then read the day's report and export it, and sign back in
// on a deep link. Along the way the page must log no errors: a Content
// Security Policy that blocked a script or a style would show up here.

const password = 'e2e-password-123';

async function sell(page: Page, customer: string, items: string[], method: 'Cash' | 'UPI') {
  const picker = page.getByRole('textbox', { name: 'Customer' });
  await picker.fill(customer);
  await page.getByRole('option', { name: `Add “${customer}”` }).click();
  for (const item of items) {
    await page.getByRole('button', { name: `Add ${item}` }).click();
  }
  await page.getByRole('button', { name: `${method}: complete the sale` }).click();
  await expect(page.getByText('Sale recorded')).toBeVisible();
}

test('a day at the counter', async ({ page }) => {
  const problems: string[] = [];
  page.on('pageerror', (e) => problems.push(e.message));
  page.on('console', (m) => {
    // The session check before signing in is an expected 401.
    if (m.type() === 'error' && !m.text().startsWith('Failed to load resource')) problems.push(m.text());
  });

  // Sign up: the person who signs up owns the new organization.
  const email = `owner-${Date.now()}@e2e.pams.local`;
  await page.goto('/signup');
  await page.getByRole('textbox', { name: /^Business name/ }).fill('E2E Café');
  await page.getByRole('textbox', { name: /^Your name/ }).fill('Erin Owner');
  await page.getByRole('textbox', { name: /^Email/ }).fill(email);
  await page.getByLabel(/^Password/).fill(password);
  await page.getByRole('button', { name: 'Create organization' }).click();
  const nav = page.getByRole('navigation');
  await expect(nav.getByRole('link', { name: 'Items' })).toBeVisible();

  // The menu.
  await nav.getByRole('link', { name: 'Items' }).click();
  for (const [name, price, group] of [
    ['Espresso', '3', 'coffee'],
    ['Croissant', '3.50', 'bakery'],
  ]) {
    await page.getByRole('button', { name: 'Add item' }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('textbox', { name: /^Name/ }).fill(name);
    await dialog.getByRole('textbox', { name: /^Price/ }).fill(price);
    await dialog.getByRole('combobox', { name: /^Group/ }).fill(group);
    await dialog.getByRole('button', { name: 'Add item' }).click();
    await expect(dialog).toBeHidden();
    await expect(page.getByRole('cell', { name, exact: true })).toBeVisible();
  }

  // Two sales: $9.50 in cash, $3.50 by UPI.
  await nav.getByRole('link', { name: 'Billing' }).click();
  await sell(page, 'Wendy Walker', ['Espresso', 'Espresso', 'Croissant'], 'Cash');
  await sell(page, 'Ravi Kumar', ['Croissant'], 'UPI');

  // Serving: hand over Wendy's coffees.
  await nav.getByRole('link', { name: 'Serving' }).click();
  await page.getByRole('button', { name: 'Deliver all of Espresso for Wendy Walker' }).click();
  await expect(page.getByRole('button', { name: 'Deliver all of Espresso for Wendy Walker' })).toBeHidden();
  await expect(page.getByRole('button', { name: 'Deliver all of Croissant for Wendy Walker' })).toBeVisible();

  // Today's report, by item, and how customers paid.
  await nav.getByRole('link', { name: 'Reports' }).click();
  await expect(page.getByText('Total sales').locator('..')).toContainText('$13.00');
  await expect(page.getByRole('img', { name: /^Paid by: Cash \$9\.50 .*UPI \$3\.50/ })).toBeVisible();
  const table = page.getByRole('region', { name: 'Totals by item, USD' }).getByRole('table');
  await expect(table.getByRole('row', { name: /^Espresso/ })).toContainText('$6.00');
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Export to Excel' }).click();
  expect((await download).suggestedFilename()).toMatch(/-report-\d{4}-\d{2}-\d{2}\.xlsx$/);

  // A fresh visit to a deep link asks for sign-in, then lands there.
  await page.context().clearCookies();
  await page.goto('/transactions');
  await expect(page).toHaveURL(/\/login/);
  await page.getByRole('textbox', { name: /^Email/ }).fill(email);
  await page.getByLabel(/^Password/).fill(password);
  await page.getByRole('button', { name: /^Sign in/ }).click();
  await expect(page.getByRole('heading', { name: 'Transactions' })).toBeVisible();
  await expect(page).toHaveURL(/\/transactions$/);
  await expect(page.getByRole('row', { name: /Wendy Walker/ })).toContainText('$9.50');

  expect(problems).toEqual([]);
});
