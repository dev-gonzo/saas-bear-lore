import { test, expect } from '@playwright/test';
import { readFileSync } from 'node:fs';

function env(name: string): string {
  const line = readFileSync(process.env.E2E_ENV_FILE ?? '../.env', 'utf8').split(/\r?\n/).find((value) => value.startsWith(`${name}=`));
  if (!line) throw new Error(`missing synthetic test setting: ${name}`);
  return line.slice(name.length + 1);
}

test('UC-031: logout com CSRF invalida a sessão', async ({ page }) => {
  await page.goto('/auth/login');
  await page.locator('input[name="username"]').fill(env('KEYCLOAK_FIXTURE_USERNAME'));
  await page.locator('input[name="password"]').fill(env('KEYCLOAK_FIXTURE_USER_PASSWORD'));
  await page.getByRole('button', { name: 'Sign In' }).click();
  await expect(page.getByRole('button', { name: /menu do usuário/i })).toBeVisible();
  const session = await page.request.get('/api/technical/session');
  const { csrfToken } = await session.json();
  const response = await page.request.post('/auth/logout', { headers: { 'X-CSRF-Token': csrfToken } });
  expect(response.status()).toBe(204);
  await expect.poll(async () => (await page.request.get('/api/me')).status()).toBe(401);
});
