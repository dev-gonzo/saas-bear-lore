import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-017/021/022: contexto técnico Core e mock de IA (REST e SSE) respeitam sessão e CSRF', async ({ page, request }) => {
  expect((await request.get('/api/technical/core-context')).status()).toBe(401);
  expect((await request.post('/api/technical/ai/mock', { data: { prompt: 'ping' } })).status()).toBe(401);
  expect((await request.get('/api/technical/ai/mock-events')).status()).toBe(401);

  const account = await loginAccountA(page);

  const ctxRes = await page.request.get('/api/technical/core-context');
  expect(ctxRes.status()).toBe(200);
  await expect(ctxRes.json()).resolves.toMatchObject({
    subject: account.subject,
    tenantId: expect.any(String),
    status: 'authorized',
  });

  const missingCsrf = await page.request.post('/api/technical/ai/mock', {
    data: { prompt: 'teste sem csrf' },
  });
  expect(missingCsrf.status()).toBe(403);

  const emptyPrompt = await page.request.post('/api/technical/ai/mock', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { prompt: '' },
  });
  expect(emptyPrompt.status()).toBe(400);

  const mockRes = await page.request.post('/api/technical/ai/mock', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { prompt: 'E2E mock determinístico sem custo' },
  });
  expect(mockRes.status()).toBe(200);
  await expect(mockRes.json()).resolves.toMatchObject({
    model: expect.stringContaining('bear-lore-mock'),
    output: expect.any(String),
  });

  const sseRes = await page.request.get('/api/technical/ai/mock-events');
  expect(sseRes.status()).toBe(200);
  expect(sseRes.headers()['content-type']).toContain('text/event-stream');
  const sseBody = await sseRes.text();
  expect(sseBody).toContain('event: completed');
  expect(sseBody).toContain('bear-lore-mock');
});

test('UC-018/047/048: isolamento entre tenants A e B impede visualização de universos alheios', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const wsARes = await pageA.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `Tenant A ${suffix}` },
  });
  expect(wsARes.status()).toBe(201);
  const wsA = (await wsARes.json()) as { id: string };
  expect(
    (
      await pageA.request.put('/api/session/workspace', {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { workspaceId: wsA.id },
      })
    ).status(),
  ).toBe(200);

  const uniARes = await pageA.request.post('/api/universes', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `Universo Secreto A ${suffix}`, description: 'Isolado do tenant B' },
  });
  expect(uniARes.status()).toBe(201);
  const uniA = (await uniARes.json()) as { id: string };

  const wsBRes = await pageB.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountB.csrfToken },
    data: { name: `Tenant B ${suffix}` },
  });
  expect(wsBRes.status()).toBe(201);
  const wsB = (await wsBRes.json()) as { id: string };
  expect(
    (
      await pageB.request.put('/api/session/workspace', {
        headers: { 'X-CSRF-Token': accountB.csrfToken },
        data: { workspaceId: wsB.id },
      })
    ).status(),
  ).toBe(200);

  const listBRes = await pageB.request.get('/api/universes');
  expect(listBRes.status()).toBe(200);
  const listB = (await listBRes.json()) as { items: Array<{ id: string }> };
  expect(listB.items.some((item) => item.id === uniA.id)).toBe(false);

  expect(
    (
      await pageB.request.put('/api/session/workspace', {
        headers: { 'X-CSRF-Token': accountB.csrfToken },
        data: { workspaceId: wsA.id },
      })
    ).status(),
  ).toBe(403);

  await ctxA.close();
  await ctxB.close();
});
