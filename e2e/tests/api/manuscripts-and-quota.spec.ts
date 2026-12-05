import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-073: reserva atômica de quota impede que dois uploads concorrentes ultrapassem o limite', async ({ page }) => {
  const account = await registerSyntheticAccountB(page);
  const suffix = uniqueSuffix();

  const wsRes = await page.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { name: `E2E Quota ${suffix}` },
  });
  expect(wsRes.status()).toBe(201);
  const ws = (await wsRes.json()) as { id: string };
  expect((await page.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': account.csrfToken }, data: { workspaceId: ws.id } })).status()).toBe(200);

  // Quota padrão = 100 MiB (104857600). Reservar 4x 23 MiB = 92 MiB (restam 8 MiB)
  const chunk23MiB = 23 * 1024 * 1024;
  for (let i = 0; i < 4; i++) {
    const r = await page.request.post('/api/artifacts/uploads', {
      headers: { 'X-CSRF-Token': account.csrfToken },
      data: { filename: `reserva-${i}.bin`, mimeType: 'application/octet-stream', sizeBytes: chunk23MiB },
    });
    expect(r.status()).toBe(201);
  }

  // Dois uploads concorrentes de 6 MiB: juntos somariam 104 MiB (> 100 MiB), logo apenas 1 pode passar
  const chunk6MiB = 6 * 1024 * 1024;
  const [resA, resB] = await Promise.all([
    page.request.post('/api/artifacts/uploads', {
      headers: { 'X-CSRF-Token': account.csrfToken },
      data: { filename: 'concorrente-1.bin', mimeType: 'application/octet-stream', sizeBytes: chunk6MiB },
    }),
    page.request.post('/api/artifacts/uploads', {
      headers: { 'X-CSRF-Token': account.csrfToken },
      data: { filename: 'concorrente-2.bin', mimeType: 'application/octet-stream', sizeBytes: chunk6MiB },
    }),
  ]);

  const statuses = [resA.status(), resB.status()].sort();
  expect(statuses).toEqual([201, 409]);

  const usage = (await (await page.request.get('/api/usage/storage')).json()) as { totalBytes: number; quotaBytes: number };
  expect(usage.totalBytes).toBeLessThanOrEqual(usage.quotaBytes);
});

test('UC-075/076/077/078/079/080/081/082: manuscrito, partes, capítulos, cenas, árvore, renomeação, reordenação e arquivamento', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();

  const wsARes = await pageA.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `E2E Manuscript A ${suffix}` },
  });
  expect(wsARes.status()).toBe(201);
  const wsA = (await wsARes.json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { workspaceId: wsA.id } })).status()).toBe(200);

  const wsBRes = await pageB.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountB.csrfToken },
    data: { name: `E2E Manuscript B ${suffix}` },
  });
  expect(wsBRes.status()).toBe(201);
  const wsB = (await wsBRes.json()) as { id: string };
  expect((await pageB.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountB.csrfToken }, data: { workspaceId: wsB.id } })).status()).toBe(200);

  const workARes = await pageA.request.post('/api/works', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { title: `Romance A ${suffix}` },
  });
  expect(workARes.status()).toBe(201);
  const workA = (await workARes.json()) as { id: string };

  // UC-075: criar raiz única Tiptap JSON e idempotência
  expect((await pageB.request.post(`/api/works/${workA.id}/manuscript`, { headers: { 'X-CSRF-Token': accountB.csrfToken } })).status()).toBe(403);

  const msCreate = await pageA.request.post(`/api/works/${workA.id}/manuscript`, { headers: { 'X-CSRF-Token': accountA.csrfToken } });
  expect(msCreate.status()).toBe(201);
  const manuscript = (await msCreate.json()) as { id: string; workId: string; content: { type: string } };
  expect(manuscript.content.type).toBe('doc');

  const msRepeat = await pageA.request.post(`/api/works/${workA.id}/manuscript`, { headers: { 'X-CSRF-Token': accountA.csrfToken } });
  expect(msRepeat.status()).toBe(200);
  expect(((await msRepeat.json()) as { id: string }).id).toBe(manuscript.id);

  // UC-076: criar parte
  const partRes = await pageA.request.post(`/api/manuscripts/${manuscript.id}/parts`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { title: 'Parte I — A Partida' },
  });
  expect(partRes.status()).toBe(201);
  const part = (await partRes.json()) as { id: string; sectionType: string; position: number; version: number };

  // UC-077: criar capítulos (vinculado à parte e avulso; rejeita parte de outro manuscrito/obra)
  const ch1Res = await pageA.request.post(`/api/manuscripts/${manuscript.id}/chapters`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { title: 'Capítulo 1', partId: part.id },
  });
  expect(ch1Res.status()).toBe(201);
  const ch1 = (await ch1Res.json()) as { id: string; version: number };

  const ch2Res = await pageA.request.post(`/api/manuscripts/${manuscript.id}/chapters`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { title: 'Prólogo' },
  });
  expect(ch2Res.status()).toBe(201);
  const ch2 = (await ch2Res.json()) as { id: string; version: number };

  // UC-078: criar cena no capítulo
  const sceneRes = await pageA.request.post(`/api/chapters/${ch1.id}/scenes`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { title: 'Cena 1 — O Porto' },
  });
  expect(sceneRes.status()).toBe(201);
  const scene = (await sceneRes.json()) as { id: string; parentId: string; version: number };
  expect(scene.parentId).toBe(ch1.id);

  // UC-079: outline reflete árvore e isola conta B
  expect((await pageB.request.get(`/api/manuscripts/${manuscript.id}/outline`)).status()).toBe(403);
  const outline1 = (await (await pageA.request.get(`/api/manuscripts/${manuscript.id}/outline`)).json()) as {
    parts: Array<{ id: string; children: Array<{ id: string; children: Array<{ id: string }> }> }>;
    chapters: Array<{ id: string }>;
  };
  expect(outline1.parts[0].id).toBe(part.id);
  expect(outline1.parts[0].children[0].id).toBe(ch1.id);
  expect(outline1.parts[0].children[0].children[0].id).toBe(scene.id);
  expect(outline1.chapters.map((c) => c.id)).toContain(ch2.id);

  // UC-080: renomear seção preservando ID e rejeitando versão obsoleta
  const renameRes = await pageA.request.patch(`/api/sections/${scene.id}`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { title: 'Cena 1 — O Cais Antigo', expectedVersion: scene.version },
  });
  expect(renameRes.status()).toBe(200);
  const renamed = (await renameRes.json()) as { id: string; title: string; version: number };
  expect(renamed.id).toBe(scene.id);
  expect(renamed.title).toBe('Cena 1 — O Cais Antigo');
  expect((await pageA.request.patch(`/api/sections/${scene.id}`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { title: 'Conflito', expectedVersion: scene.version } })).status()).toBe(409);

  // UC-081: reordenar seção e rejeitar ciclo/hierarquia inválida
  expect(
    (
      await pageA.request.put(`/api/sections/${ch1.id}/position`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { parentId: ch1.id, position: 0, expectedVersion: ch1.version },
      })
    ).status(),
  ).toBe(409);

  const reorderRes = await pageA.request.put(`/api/sections/${ch2.id}/position`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { parentId: part.id, position: 0, expectedVersion: ch2.version },
  });
  expect(reorderRes.status()).toBe(200);

  const outline2 = (await (await pageA.request.get(`/api/manuscripts/${manuscript.id}/outline`)).json()) as {
    parts: Array<{ children: Array<{ id: string }> }>;
    chapters: Array<{ id: string }>;
  };
  expect(outline2.parts[0].children.map((c) => c.id)).toEqual([ch2.id, ch1.id]);
  expect(outline2.chapters).toEqual([]);

  // UC-082: arquivar seção oculta da estrutura ativa
  expect((await pageA.request.post(`/api/sections/${renamed.id}/archive`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(204);
  const outline3 = (await (await pageA.request.get(`/api/manuscripts/${manuscript.id}/outline`)).json()) as {
    parts: Array<{ children: Array<{ id: string; children?: Array<{ id: string }> }> }>;
  };
  const ch1Node = outline3.parts[0].children.find((c) => c.id === ch1.id);
  expect(ch1Node?.children ?? []).toEqual([]);

  await ctxA.close();
  await ctxB.close();
});
