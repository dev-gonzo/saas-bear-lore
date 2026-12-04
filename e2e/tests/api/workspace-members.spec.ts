import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-038/039/040/041/042/043: convite, aceite, papéis, permissões e revogação entre contas A e B', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const wsRes = await pageA.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `E2E Collab ${suffix}` },
  });
  expect(wsRes.status()).toBe(201);
  const workspace = (await wsRes.json()) as { id: string; name: string; version: number };

  // Isolamento antes do convite
  expect((await pageB.request.get(`/api/workspaces/${workspace.id}/members`)).status()).toBe(403);
  expect(
    (
      await pageB.request.post(`/api/workspaces/${workspace.id}/invitations`, {
        headers: { 'X-CSRF-Token': accountB.csrfToken },
        data: { email: accountB.email, role: 'VIEWER' },
      })
    ).status(),
  ).toBe(403);

  // UC-039: entrada inválida rejeitada e convite válido criado
  const invalidInvite = await pageA.request.post(`/api/workspaces/${workspace.id}/invitations`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { email: 'invalid-email', role: 'OWNER' },
  });
  expect(invalidInvite.status()).toBe(400);

  const inviteRes = await pageA.request.post(`/api/workspaces/${workspace.id}/invitations`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { email: accountB.email, role: 'VIEWER' },
  });
  expect(inviteRes.status()).toBe(201);
  const invite = (await inviteRes.json()) as { id: string; email: string; role: string; token: string };
  expect(invite.token).toHaveLength(64);

  // UC-040: conta A (e-mail divergente) não pode aceitar convite de B
  const wrongAccept = await pageA.request.post(`/api/invitations/${invite.token}/accept`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
  });
  expect(wrongAccept.status()).toBe(403);

  // UC-040: conta B aceita o convite e reutilização do token é bloqueada
  const acceptRes = await pageB.request.post(`/api/invitations/${invite.token}/accept`, {
    headers: { 'X-CSRF-Token': accountB.csrfToken },
  });
  expect(acceptRes.status()).toBe(200);
  await expect(acceptRes.json()).resolves.toMatchObject({ id: workspace.id, role: 'VIEWER' });

  const reuseRes = await pageB.request.post(`/api/invitations/${invite.token}/accept`, {
    headers: { 'X-CSRF-Token': accountB.csrfToken },
  });
  expect(reuseRes.status()).toBe(403);

  // UC-041: conta A lista membros; conta B (VIEWER) não gerencia membros
  const membersRes = await pageA.request.get(`/api/workspaces/${workspace.id}/members`);
  expect(membersRes.status()).toBe(200);
  const membersBody = (await membersRes.json()) as { items: Array<{ subject: string; role: string }> };
  expect(membersBody.items).toEqual(
    expect.arrayContaining([
      { subject: accountA.subject, role: 'OWNER' },
      { subject: accountB.subject, role: 'VIEWER' },
    ]),
  );
  expect((await pageB.request.get(`/api/workspaces/${workspace.id}/members`)).status()).toBe(403);

  // UC-038: VIEWER seleciona workspace, lê universos, mas não cria universo nem renomeia workspace
  expect(
    (
      await pageB.request.put('/api/session/workspace', {
        headers: { 'X-CSRF-Token': accountB.csrfToken },
        data: { workspaceId: workspace.id },
      })
    ).status(),
  ).toBe(200);
  expect((await pageB.request.get('/api/universes')).status()).toBe(200);
  expect(
    (
      await pageB.request.post('/api/universes', {
        headers: { 'X-CSRF-Token': accountB.csrfToken },
        data: { name: `Blocked Viewer Universe ${suffix}`, description: 'Não permitido para VIEWER' },
      })
    ).status(),
  ).toBe(403);
  expect(
    (
      await pageB.request.patch(`/api/workspaces/${workspace.id}`, {
        headers: { 'X-CSRF-Token': accountB.csrfToken },
        data: { name: `Blocked Rename ${suffix}`, expectedVersion: workspace.version },
      })
    ).status(),
  ).toBe(403);

  // UC-042: conta A promove conta B para EDITOR e último OWNER não pode ser rebaixado
  const demoteOwnerRes = await pageA.request.patch(`/api/workspaces/${workspace.id}/members/${accountA.subject}`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { role: 'VIEWER' },
  });
  expect(demoteOwnerRes.status()).toBe(409);

  const promoteRes = await pageA.request.patch(`/api/workspaces/${workspace.id}/members/${accountB.subject}`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { role: 'EDITOR' },
  });
  expect(promoteRes.status()).toBe(200);
  await expect(promoteRes.json()).resolves.toMatchObject({ subject: accountB.subject, role: 'EDITOR' });

  // Efeito imediato da promoção: conta B (EDITOR) cria universo
  const createUniverseRes = await pageB.request.post('/api/universes', {
    headers: { 'X-CSRF-Token': accountB.csrfToken },
    data: { name: `Editor Universe ${suffix}`, description: 'Criado após promoção para EDITOR' },
  });
  expect(createUniverseRes.status()).toBe(201);

  // UC-043: conta A revoga conta B e acesso subsequente é negado
  const revokeRes = await pageA.request.delete(`/api/workspaces/${workspace.id}/members/${accountB.subject}`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
  });
  expect(revokeRes.status()).toBe(204);

  const reselectRes = await pageB.request.put('/api/session/workspace', {
    headers: { 'X-CSRF-Token': accountB.csrfToken },
    data: { workspaceId: workspace.id },
  });
  expect(reselectRes.status()).toBe(403);

  const listAfterRevoke = await pageB.request.get('/api/workspaces');
  expect(listAfterRevoke.status()).toBe(200);
  const wsList = (await listAfterRevoke.json()) as { items: Array<{ id: string }> };
  expect(wsList.items.some((item) => item.id === workspace.id)).toBe(false);

  await ctxA.close();
  await ctxB.close();
});
