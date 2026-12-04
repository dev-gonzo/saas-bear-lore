import { test, expect, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';

function env(name: string): string {
  const line = readFileSync(process.env.E2E_ENV_FILE ?? '../.env', 'utf8').split(/\r?\n/).find((value) => value.startsWith(`${name}=`));
  if (!line) throw new Error(`missing synthetic test setting: ${name}`);
  return line.slice(name.length + 1);
}

async function login(page: Page): Promise<void> {
  await page.goto('/auth/login');
  await page.locator('input[name="username"]').fill(env('KEYCLOAK_FIXTURE_USERNAME'));
  await page.locator('input[name="password"]').fill(env('KEYCLOAK_FIXTURE_USER_PASSWORD'));
  await page.getByRole('button', { name: 'Sign In' }).click();
  await expect(page).toHaveURL(/\/$/);
}

test('UC-034/035/036/037: workspace pessoal é criado, selecionado e renomeado', async ({ page }) => {
  await login(page);
  const session = await page.request.get('/api/technical/session');
  const { csrfToken } = await session.json();
  const suffix = `${Date.now()}-${Math.random().toString(16).slice(2, 8)}`;

  const created = await page.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': csrfToken },
    data: { name: `E2E Workspace ${suffix}` },
  });
  expect(created.status()).toBe(201);
  const workspace = await created.json();
  expect(workspace).toMatchObject({ id: expect.any(String), name: `E2E Workspace ${suffix}`, role: 'OWNER', version: expect.any(Number) });

  const selected = await page.request.put('/api/session/workspace', {
    headers: { 'X-CSRF-Token': csrfToken },
    data: { workspaceId: workspace.id },
  });
  expect(selected.status()).toBe(200);

  const renamed = await page.request.patch(`/api/workspaces/${workspace.id}`, {
    headers: { 'X-CSRF-Token': csrfToken },
    data: { name: `E2E Renamed ${suffix}`, expectedVersion: workspace.version },
  });
  expect(renamed.status()).toBe(200);
  await expect(renamed.json()).resolves.toMatchObject({ id: workspace.id, name: `E2E Renamed ${suffix}`, version: workspace.version + 1 });
});

test('UC-047/048: universo pertence e aparece somente no workspace ativo', async ({ page }) => {
  await login(page);
  const session = await page.request.get('/api/technical/session');
  const { csrfToken } = await session.json();
  const suffix = `${Date.now()}-${Math.random().toString(16).slice(2, 8)}`;

  const workspaceResponse = await page.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': csrfToken },
    data: { name: `E2E Universe Workspace ${suffix}` },
  });
  expect(workspaceResponse.status()).toBe(201);
  const workspace = await workspaceResponse.json();
  expect((await page.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': csrfToken }, data: { workspaceId: workspace.id } })).status()).toBe(200);

  const universeResponse = await page.request.post('/api/universes', {
    headers: { 'X-CSRF-Token': csrfToken },
    data: { name: `E2E Universe ${suffix}`, description: 'Dados sintéticos de regressão.' },
  });
  expect(universeResponse.status()).toBe(201);
  const universe = await universeResponse.json();
  expect(universe).toMatchObject({ id: expect.any(String), workspaceId: workspace.id, name: `E2E Universe ${suffix}`, version: 1 });

  const listResponse = await page.request.get('/api/universes');
  expect(listResponse.status()).toBe(200);
  const list = await listResponse.json();
  expect(list.items).toEqual(expect.arrayContaining([expect.objectContaining({ id: universe.id, workspaceId: workspace.id, name: `E2E Universe ${suffix}` })]));
});
