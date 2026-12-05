import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-049/050/051: editar com versão otimista, arquivar e restaurar universo com isolamento entre tenants', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const wsARes = await pageA.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `E2E UniLifecycle A ${suffix}` },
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

  const wsBRes = await pageB.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountB.csrfToken },
    data: { name: `E2E UniLifecycle B ${suffix}` },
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

  const createdRes = await pageA.request.post('/api/universes', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `Universo Original ${suffix}`, description: 'Descrição inicial.' },
  });
  expect(createdRes.status()).toBe(201);
  const universe = (await createdRes.json()) as { id: string; version: number };

  // UC-049: validações de entrada, CSRF e isolamento
  expect(
    (
      await pageA.request.patch(`/api/universes/${universe.id}`, {
        data: { name: 'Sem CSRF', description: '', expectedVersion: universe.version },
      })
    ).status(),
  ).toBe(403);

  expect(
    (
      await pageA.request.patch(`/api/universes/${universe.id}`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { name: '', description: '', expectedVersion: universe.version },
      })
    ).status(),
  ).toBe(400);

  // Conta B (outro workspace) não pode editar universo de A
  expect(
    (
      await pageB.request.patch(`/api/universes/${universe.id}`, {
        headers: { 'X-CSRF-Token': accountB.csrfToken },
        data: { name: 'Invasão B', description: '', expectedVersion: universe.version },
      })
    ).status(),
  ).toBe(409);

  // UC-049: edição válida incrementa versão e edição concorrente retorna 409
  const updatedRes = await pageA.request.patch(`/api/universes/${universe.id}`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `Universo Editado ${suffix}`, description: 'Descrição atualizada.', expectedVersion: universe.version },
  });
  expect(updatedRes.status()).toBe(200);
  const updated = (await updatedRes.json()) as { id: string; name: string; description: string; version: number };
  expect(updated).toMatchObject({
    id: universe.id,
    name: `Universo Editado ${suffix}`,
    description: 'Descrição atualizada.',
    version: universe.version + 1,
  });

  const conflictRes = await pageA.request.patch(`/api/universes/${universe.id}`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: 'Edição Obsoleta', description: '', expectedVersion: universe.version },
  });
  expect(conflictRes.status()).toBe(409);

  // UC-050: conta B não arquiva universo de A
  expect(
    (
      await pageB.request.post(`/api/universes/${universe.id}/archive`, {
        headers: { 'X-CSRF-Token': accountB.csrfToken },
      })
    ).status(),
  ).toBe(404);

  // UC-050: arquivar oculta da lista ativa, mas preserva para consulta autorizada
  const archiveRes = await pageA.request.post(`/api/universes/${universe.id}/archive`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
  });
  expect(archiveRes.status()).toBe(204);

  expect(
    (
      await pageA.request.post(`/api/universes/${universe.id}/archive`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
      })
    ).status(),
  ).toBe(404);

  const activeAfterArchive = (await (await pageA.request.get('/api/universes')).json()) as { items: Array<{ id: string }> };
  expect(activeAfterArchive.items.some((item) => item.id === universe.id)).toBe(false);

  const archivedList = (await (await pageA.request.get('/api/universes?includeArchived=true')).json()) as {
    items: Array<{ id: string; name: string; archivedAt?: string }>;
  };
  expect(archivedList.items).toEqual(
    expect.arrayContaining([
      expect.objectContaining({ id: universe.id, name: `Universo Editado ${suffix}`, archivedAt: expect.any(String) }),
    ]),
  );

  // UC-051: conta B não restaura universo de A
  expect(
    (
      await pageB.request.post(`/api/universes/${universe.id}/restore`, {
        headers: { 'X-CSRF-Token': accountB.csrfToken },
      })
    ).status(),
  ).toBe(404);

  // UC-051: restaurar reativa na lista ativa sem duplicação
  const restoreRes = await pageA.request.post(`/api/universes/${universe.id}/restore`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
  });
  expect(restoreRes.status()).toBe(204);

  expect(
    (
      await pageA.request.post(`/api/universes/${universe.id}/restore`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
      })
    ).status(),
  ).toBe(404);

  const activeAfterRestore = (await (await pageA.request.get('/api/universes')).json()) as {
    items: Array<{ id: string; name: string; archivedAt?: string }>;
  };
  const matches = activeAfterRestore.items.filter((item) => item.id === universe.id);
  expect(matches).toHaveLength(1);
  expect(matches[0]).toMatchObject({ id: universe.id, name: `Universo Editado ${suffix}` });
  expect(matches[0].archivedAt).toBeUndefined();

  await ctxA.close();
  await ctxB.close();
});
