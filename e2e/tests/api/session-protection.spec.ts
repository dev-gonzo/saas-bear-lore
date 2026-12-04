import { test, expect } from '@playwright/test';

test('UC-016/030/035: APIs de sessão e workspaces negam acesso anônimo', async ({ request }) => {
  for (const path of ['/api/me', '/api/technical/session', '/api/workspaces']) {
    const response = await request.get(path);
    expect(response.status(), path).toBe(401);
  }
});

test('UC-014/015: SPA e origem pública permanecem acessíveis', async ({ request }) => {
  const response = await request.get('/');
  expect(response.ok()).toBeTruthy();
  await expect(response.text()).resolves.toContain('<app-root>');
});
