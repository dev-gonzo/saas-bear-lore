import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-052/053/054/055/056/057/058: ciclo completo de obras, vínculos, arquivamento e ACL restrita', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();

  // Workspaces e universos separados A e B
  const wsARes = await pageA.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `E2E Works A ${suffix}` },
  });
  expect(wsARes.status()).toBe(201);
  const wsA = (await wsARes.json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { workspaceId: wsA.id } })).status()).toBe(200);

  const uniARes = await pageA.request.post('/api/universes', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `Universo A ${suffix}`, description: 'Escopo A' },
  });
  expect(uniARes.status()).toBe(201);
  const uniA = (await uniARes.json()) as { id: string };

  const wsBRes = await pageB.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountB.csrfToken },
    data: { name: `E2E Works B ${suffix}` },
  });
  expect(wsBRes.status()).toBe(201);
  const wsB = (await wsBRes.json()) as { id: string };
  expect((await pageB.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountB.csrfToken }, data: { workspaceId: wsB.id } })).status()).toBe(200);

  const uniBRes = await pageB.request.post('/api/universes', {
    headers: { 'X-CSRF-Token': accountB.csrfToken },
    data: { name: `Universo B ${suffix}`, description: 'Escopo B' },
  });
  expect(uniBRes.status()).toBe(201);
  const uniB = (await uniBRes.json()) as { id: string };

  // UC-052: obra independente, obra em universo A e rejeição de universo de outro tenant
  expect(
    (
      await pageA.request.post('/api/works', {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { title: `Cruzada Indevida ${suffix}`, universeId: uniB.id },
      })
    ).status(),
  ).toBe(403);

  expect(
    (
      await pageA.request.post('/api/works', {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { title: '' },
      })
    ).status(),
  ).toBe(400);

  const indepRes = await pageA.request.post('/api/works', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { title: `Obra Independente ${suffix}`, synopsis: 'Sinopse 1', genre: 'Fantasia', language: 'pt-BR' },
  });
  expect(indepRes.status()).toBe(201);
  const indepWork = (await indepRes.json()) as { id: string; universeId: string | null; version: number };
  expect(indepWork.universeId).toBeNull();

  const linkedRes = await pageA.request.post('/api/works', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { title: `Obra Universo A ${suffix}`, universeId: uniA.id },
  });
  expect(linkedRes.status()).toBe(201);
  const linkedWork = (await linkedRes.json()) as { id: string; universeId: string | null; version: number };
  expect(linkedWork.universeId).toBe(uniA.id);

  // UC-053: filtros por universo, independentes e isolamento de B
  const byUni = (await (await pageA.request.get(`/api/works?universeId=${uniA.id}`)).json()) as { items: Array<{ id: string }> };
  expect(byUni.items.map((w) => w.id)).toContain(linkedWork.id);
  expect(byUni.items.map((w) => w.id)).not.toContain(indepWork.id);

  const byIndep = (await (await pageA.request.get('/api/works?independent=true')).json()) as { items: Array<{ id: string }> };
  expect(byIndep.items.map((w) => w.id)).toContain(indepWork.id);
  expect(byIndep.items.map((w) => w.id)).not.toContain(linkedWork.id);

  const listB = (await (await pageB.request.get('/api/works')).json()) as { items: Array<{ id: string }> };
  expect(listB.items.some((w) => w.id === linkedWork.id || w.id === indepWork.id)).toBe(false);

  // UC-054: editar metadados com versão otimista e conflito 409
  const editRes = await pageA.request.patch(`/api/works/${indepWork.id}`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { title: `Obra Editada ${suffix}`, synopsis: 'Nova sinopse', genre: 'Ficção', language: 'en', expectedVersion: indepWork.version },
  });
  expect(editRes.status()).toBe(200);
  const edited = (await editRes.json()) as { title: string; synopsis: string; genre: string; language: string; version: number };
  expect(edited).toMatchObject({ title: `Obra Editada ${suffix}`, synopsis: 'Nova sinopse', genre: 'Ficção', language: 'en', version: indepWork.version + 1 });

  expect(
    (
      await pageA.request.patch(`/api/works/${indepWork.id}`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { title: 'Conflito', synopsis: '', genre: '', language: 'pt-BR', expectedVersion: indepWork.version },
      })
    ).status(),
  ).toBe(409);

  // UC-055: vincular obra a universo e negar vínculo cruzado
  expect(
    (
      await pageA.request.put(`/api/works/${indepWork.id}/universe`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { universeId: uniB.id, expectedVersion: edited.version },
      })
    ).status(),
  ).toBe(403);

  const linkRes = await pageA.request.put(`/api/works/${indepWork.id}/universe`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { universeId: uniA.id, expectedVersion: edited.version },
  });
  expect(linkRes.status()).toBe(200);
  const linkedUpdated = (await linkRes.json()) as { universeId: string | null; version: number };
  expect(linkedUpdated.universeId).toBe(uniA.id);

  // UC-056 & UC-057: arquivar bloqueia edição normal e restaurar preserva identidade e histórico
  expect((await pageA.request.post(`/api/works/${indepWork.id}/archive`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(204);
  expect(
    (
      await pageA.request.patch(`/api/works/${indepWork.id}`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { title: 'Bloqueado', synopsis: '', genre: '', language: 'pt-BR', expectedVersion: linkedUpdated.version + 1 },
      })
    ).status(),
  ).toBe(409);

  const activeAfterArchive = (await (await pageA.request.get('/api/works')).json()) as { items: Array<{ id: string }> };
  expect(activeAfterArchive.items.some((w) => w.id === indepWork.id)).toBe(false);

  expect((await pageA.request.post(`/api/works/${indepWork.id}/restore`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(204);
  const activeAfterRestore = (await (await pageA.request.get('/api/works')).json()) as { items: Array<{ id: string; title: string; synopsis: string; version: number }> };
  const restored = activeAfterRestore.items.find((w) => w.id === indepWork.id);
  expect(restored).toMatchObject({ id: indepWork.id, title: `Obra Editada ${suffix}`, synopsis: 'Nova sinopse', version: linkedUpdated.version + 2 });

  // UC-058: restringir acesso por obra sem ampliar permissões do workspace
  const inviteRes = await pageA.request.post(`/api/workspaces/${wsA.id}/invitations`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { email: accountB.email, role: 'VIEWER' },
  });
  expect(inviteRes.status()).toBe(201);
  const { token } = (await inviteRes.json()) as { token: string };
  expect((await pageB.request.post(`/api/invitations/${token}/accept`, { headers: { 'X-CSRF-Token': accountB.csrfToken } })).status()).toBe(200);
  expect((await pageB.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountB.csrfToken }, data: { workspaceId: wsA.id } })).status()).toBe(200);

  // Restringir sem incluir conta B: conta B não vê na lista nem em URL direta
  expect(
    (
      await pageA.request.put(`/api/works/${indepWork.id}/permissions`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { restricted: true, members: [] },
      })
    ).status(),
  ).toBe(200);

  const bListRestricted = (await (await pageB.request.get('/api/works')).json()) as { items: Array<{ id: string }> };
  expect(bListRestricted.items.some((w) => w.id === indepWork.id)).toBe(false);
  expect(bListRestricted.items.some((w) => w.id === linkedWork.id)).toBe(true);
  expect((await pageB.request.get(`/api/works/${indepWork.id}`)).status()).toBe(404);

  // Conceder permissão específica WRITE na obra para B (que é VIEWER no workspace): lê, mas continua sem escrita
  expect(
    (
      await pageA.request.put(`/api/works/${indepWork.id}/permissions`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { restricted: true, members: [{ subject: accountB.subject, accessLevel: 'WRITE' }] },
      })
    ).status(),
  ).toBe(200);

  expect((await pageB.request.get(`/api/works/${indepWork.id}`)).status()).toBe(200);
  expect(
    (
      await pageB.request.patch(`/api/works/${indepWork.id}`, {
        headers: { 'X-CSRF-Token': accountB.csrfToken },
        data: { title: 'Tentativa VIEWER', synopsis: '', genre: '', language: 'pt-BR', expectedVersion: restored!.version },
      })
    ).status(),
  ).toBe(403);

  await ctxA.close();
  await ctxB.close();
});
