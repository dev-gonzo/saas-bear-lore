import { test, expect } from '@playwright/test';
import { readFileSync } from 'node:fs';

function env(name: string): string {
  const line = readFileSync(process.env.E2E_ENV_FILE ?? '../.env', 'utf8').split(/\r?\n/).find((value) => value.startsWith(`${name}=`));
  if (!line) throw new Error(`missing synthetic test setting: ${name}`);
  return line.slice(name.length + 1);
}

test('UC-036/018: sessão autenticada não seleciona workspace sem associação', async ({ page }) => {
  await page.goto('/auth/login');
  await page.locator('input[name="username"]').fill(env('KEYCLOAK_FIXTURE_USERNAME'));
  await page.locator('input[name="password"]').fill(env('KEYCLOAK_FIXTURE_USER_PASSWORD'));
  await page.getByRole('button', { name: 'Sign In' }).click();
  const session = await page.request.get('/api/technical/session');
  const { csrfToken, workspaceId: before } = await session.json();
  const response = await page.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': csrfToken }, data: { workspaceId: '11111111-1111-4111-8111-111111111112' } });
  expect(response.status()).toBe(403);
  const after = await page.request.get('/api/technical/session');
  expect((await after.json()).workspaceId).toBe(before);
});
