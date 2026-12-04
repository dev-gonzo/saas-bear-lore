import { test, expect } from '@playwright/test';
import { readFileSync } from 'node:fs';

function env(name: string): string {
  const line = readFileSync(process.env.E2E_ENV_FILE ?? '../.env', 'utf8').split(/\r?\n/).find((value) => value.startsWith(`${name}=`));
  if (!line) throw new Error(`missing synthetic test setting: ${name}`);
  return line.slice(name.length + 1);
}

test('UC-035: sessão autenticada recebe coleção de workspaces autorizados', async ({ page }) => {
  await page.goto('/auth/login');
  await page.locator('input[name="username"]').fill(env('KEYCLOAK_FIXTURE_USERNAME'));
  await page.locator('input[name="password"]').fill(env('KEYCLOAK_FIXTURE_USER_PASSWORD'));
  await page.getByRole('button', { name: 'Sign In' }).click();
  const response = await page.request.get('/api/workspaces');
  expect(response.status()).toBe(200);
  const body = await response.json();
  expect(Array.isArray(body.items)).toBeTruthy();
  for (const workspace of body.items) expect(workspace).toMatchObject({ id: expect.any(String), name: expect.any(String), role: expect.any(String), version: expect.any(Number) });
});
