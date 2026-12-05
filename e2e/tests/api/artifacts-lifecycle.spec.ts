import { createHash } from 'node:crypto';
import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-063/064/065/066/067/068/070/071/072: listagem, download, metadados, versões, vínculo, lixeira e uso de armazenamento', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();

  // Workspaces A e B
  const wsARes = await pageA.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `E2E ArtLife A ${suffix}` },
  });
  expect(wsARes.status()).toBe(201);
  const wsA = (await wsARes.json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { workspaceId: wsA.id } })).status()).toBe(200);

  const wsBRes = await pageB.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountB.csrfToken },
    data: { name: `E2E ArtLife B ${suffix}` },
  });
  expect(wsBRes.status()).toBe(201);
  const wsB = (await wsBRes.json()) as { id: string };
  expect((await pageB.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountB.csrfToken }, data: { workspaceId: wsB.id } })).status()).toBe(200);

  // Obras A e B
  const workARes = await pageA.request.post('/api/works', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { title: `Obra Artefato A ${suffix}` },
  });
  expect(workARes.status()).toBe(201);
  const workA = (await workARes.json()) as { id: string };

  const workBRes = await pageB.request.post('/api/works', {
    headers: { 'X-CSRF-Token': accountB.csrfToken },
    data: { title: `Obra Artefato B ${suffix}` },
  });
  expect(workBRes.status()).toBe(201);
  const workB = (await workBRes.json()) as { id: string };

  // Upload e promoção v1
  const v1Bytes = Buffer.from(`Versão 1 ${suffix}`, 'utf8');
  const v1Sha = createHash('sha256').update(v1Bytes).digest('hex');
  const init1 = await pageA.request.post('/api/artifacts/uploads', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { filename: 'manuscrito.txt', mimeType: 'text/plain', sizeBytes: v1Bytes.length, workId: workA.id },
  });
  expect(init1.status()).toBe(201);
  const res1 = (await init1.json()) as { id: string; uploadUrl: string };
  expect((await pageA.request.put(res1.uploadUrl, { headers: { 'Content-Type': 'text/plain' }, data: v1Bytes })).status()).toBe(204);
  expect((await pageA.request.post(`/api/artifacts/uploads/${res1.id}/complete`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { sha256: v1Sha } })).status()).toBe(200);

  // UC-064: versão em quarentena é negada no download
  expect((await pageA.request.post(`/api/artifacts/${res1.id}/download`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(409);

  expect((await pageA.request.post(`/api/artifacts/${res1.id}/scan`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(202);
  let artifactVersion = 0;
  await expect
    .poll(
      async () => {
        const res = await pageA.request.get(`/api/artifacts/${res1.id}`);
        if (!res.ok()) return '';
        const body = (await res.json()) as { status: string; version: number };
        artifactVersion = body.version;
        return body.status;
      },
      { timeout: 20000, intervals: [300, 600, 1000] },
    )
    .toBe('AVAILABLE');

  // UC-063: listagem filtrada não expõe chaves físicas
  const listRes = await pageA.request.get(`/api/artifacts?mimeType=text/plain&workId=${workA.id}&status=AVAILABLE`);
  expect(listRes.status()).toBe(200);
  const listBody = (await listRes.json()) as { items: Array<Record<string, unknown>> };
  const listed = listBody.items.find((i) => i['id'] === res1.id);
  expect(listed).toBeTruthy();
  expect(listed!['quarantineKey']).toBeUndefined();
  expect(listed!['storageKey']).toBeUndefined();

  // UC-064: download autorizado emite URL curta e outro tenant é negado
  const dlAuth = await pageA.request.post(`/api/artifacts/${res1.id}/download`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
  });
  expect(dlAuth.status()).toBe(200);
  const { downloadUrl } = (await dlAuth.json()) as { downloadUrl: string };
  expect(await (await pageA.request.get(downloadUrl)).text()).toBe(v1Bytes.toString('utf8'));
  expect((await pageB.request.post(`/api/artifacts/${res1.id}/download`, { headers: { 'X-CSRF-Token': accountB.csrfToken } })).status()).toBe(404);

  // UC-065: editar metadados preserva checksum; versão obsoleta retorna 409
  const patchRes = await pageA.request.patch(`/api/artifacts/${res1.id}`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `Manuscrito Revisado ${suffix}`, description: 'Notas da revisão', tags: ['capitulo-1', 'rascunho'], expectedVersion: artifactVersion },
  });
  expect(patchRes.status()).toBe(200);
  const patched = (await patchRes.json()) as { name: string; sha256: string; version: number; tags: string[] };
  expect(patched.sha256).toBe(v1Sha);
  expect(patched.tags).toEqual(['capitulo-1', 'rascunho']);
  expect(
    (
      await pageA.request.patch(`/api/artifacts/${res1.id}`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { name: 'Conflito', description: '', tags: [], expectedVersion: artifactVersion },
      })
    ).status(),
  ).toBe(409);

  // UC-066 & UC-067: adicionar v2 sem substituir v1 enquanto pendente
  const v2Bytes = Buffer.from(`Versão 2 ampliada ${suffix}`, 'utf8');
  const v2Sha = createHash('sha256').update(v2Bytes).digest('hex');
  const init2 = await pageA.request.post(`/api/artifacts/${res1.id}/versions`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { mimeType: 'text/plain', sizeBytes: v2Bytes.length },
  });
  expect(init2.status()).toBe(201);
  const res2 = (await init2.json()) as { versionNumber: number; uploadUrl: string };
  expect(res2.versionNumber).toBe(2);

  // Enquanto v2 está pendente, v1 continua acessível
  const dlWhilePending = await pageA.request.post(`/api/artifacts/${res1.id}/download`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
  });
  expect(dlWhilePending.status()).toBe(200);
  expect(((await dlWhilePending.json()) as { versionNumber: number }).versionNumber).toBe(1);

  expect((await pageA.request.put(res2.uploadUrl, { headers: { 'Content-Type': 'text/plain' }, data: v2Bytes })).status()).toBe(204);
  expect((await pageA.request.post(`/api/artifacts/uploads/${res1.id}/complete`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { sha256: v2Sha, versionNumber: 2 } })).status()).toBe(200);
  expect((await pageA.request.post(`/api/artifacts/${res1.id}/scan?versionNumber=2`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(202);

  await expect
    .poll(
      async () => {
        const vRes = await pageA.request.get(`/api/artifacts/${res1.id}/versions`);
        if (!vRes.ok()) return '';
        const vBody = (await vRes.json()) as { items: Array<{ versionNumber: number; status: string; isCurrent: boolean }> };
        const v2 = vBody.items.find((v) => v.versionNumber === 2);
        return v2?.isCurrent ? v2.status : '';
      },
      { timeout: 20000, intervals: [300, 600, 1000] },
    )
    .toBe('AVAILABLE');

  // Conta B não enumera versões de A
  expect((await pageB.request.get(`/api/artifacts/${res1.id}/versions`)).status()).toBe(404);

  // UC-068: vínculo cruzado falha sem mover objeto
  expect(
    (
      await pageA.request.put(`/api/artifacts/${res1.id}/work`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { workId: workB.id, expectedVersion: patched.version + 1 },
      })
    ).status(),
  ).toBe(403);

  // UC-072: medição de armazenamento soma v1 + v2 sem duplicidade
  const usageRes = await pageA.request.get('/api/usage/storage');
  expect(usageRes.status()).toBe(200);
  await expect(usageRes.json()).resolves.toMatchObject({
    workspaceId: wsA.id,
    totalBytes: v1Bytes.length + v2Bytes.length,
    versionCount: 2,
    artifactCount: 1,
  });

  // UC-070 & UC-071: enviar à lixeira oculta e bloqueia download; restaurar reabilita
  expect((await pageA.request.post(`/api/artifacts/${res1.id}/trash`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(204);
  const afterTrashList = (await (await pageA.request.get('/api/artifacts')).json()) as { items: Array<{ id: string }> };
  expect(afterTrashList.items.some((i) => i.id === res1.id)).toBe(false);
  expect((await pageA.request.post(`/api/artifacts/${res1.id}/download`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(409);

  expect((await pageA.request.post(`/api/artifacts/${res1.id}/restore`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(204);
  const afterRestoreList = (await (await pageA.request.get('/api/artifacts')).json()) as { items: Array<{ id: string }> };
  expect(afterRestoreList.items.some((i) => i.id === res1.id)).toBe(true);
  expect((await pageA.request.post(`/api/artifacts/${res1.id}/download`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(200);

  await ctxA.close();
  await ctxB.close();
});
