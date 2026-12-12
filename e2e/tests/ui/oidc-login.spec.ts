import { test, expect } from '@playwright/test';
import { readFileSync } from 'node:fs';

function env(name: string): string {
  const line = readFileSync(process.env.E2E_ENV_FILE ?? '../.env', 'utf8').split(/\r?\n/).find((value) => value.startsWith(`${name}=`));
  if (!line) throw new Error(`missing synthetic test setting: ${name}`);
  return line.slice(name.length + 1);
}

test('UC-016/030: login OIDC cria sessão e expõe o perfil sintético', async ({ page }) => {
  await page.goto('/auth/login');
  await page.locator('input[name="username"]').fill(env('KEYCLOAK_FIXTURE_USERNAME'));
  await page.locator('input[name="password"]').fill(env('KEYCLOAK_FIXTURE_USER_PASSWORD'));
  await page.getByRole('button', { name: 'Sign In' }).click();
  await expect(page).toHaveURL(/localhost:8080\/$/);
  await expect(page.getByRole('button', { name: /menu do usuário/i })).toBeVisible();
});

test('UC-046: menu da conta respeita o tema claro', async ({ page }) => {
  await page.goto('/auth/login');
  await page.locator('input[name="username"]').fill(env('KEYCLOAK_FIXTURE_USERNAME'));
  await page.locator('input[name="password"]').fill(env('KEYCLOAK_FIXTURE_USER_PASSWORD'));
  await page.getByRole('button', { name: 'Sign In' }).click();
  await expect(page).toHaveURL(/localhost:8080\/$/);

  await page.getByRole('button', { name: /menu do usuário/i }).click();
  await page.getByRole('button', { name: 'Claro', exact: true }).click();
  await expect.poll(() => page.evaluate(() => document.documentElement.dataset.theme)).toBe('light');

  const popover = page.locator('.user-popover');
  await expect(popover).toBeVisible();
  await expect(popover).toHaveCSS('background-color', 'rgb(255, 255, 255)');
  await expect(popover).toHaveCSS('color', 'rgb(23, 21, 38)');

  const logo = page.locator('.app-brand img');
  await expect(logo).toHaveAttribute('src', '/logo-black.png');
  await expect(logo).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await expect(logo).toHaveCSS('border-top-width', '0px');
  await expect(logo).toHaveCSS('box-shadow', 'none');
});
