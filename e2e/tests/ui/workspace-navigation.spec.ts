import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-044: navegação exibe workspace ativo, papel do membro e seção selecionada', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const wsName = `E2E Nav ${suffix}`;
  const wsRes = await pageA.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: wsName },
  });
  expect(wsRes.status()).toBe(201);
  const workspace = (await wsRes.json()) as { id: string };

  const inviteRes = await pageA.request.post(`/api/workspaces/${workspace.id}/invitations`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { email: accountB.email, role: 'VIEWER' },
  });
  expect(inviteRes.status()).toBe(201);
  const invite = (await inviteRes.json()) as { token: string };

  const acceptRes = await pageB.request.post(`/api/invitations/${invite.token}/accept`, {
    headers: { 'X-CSRF-Token': accountB.csrfToken },
  });
  expect(acceptRes.status()).toBe(200);

  await pageB.reload();
  await pageB.locator('button.workspace-switcher').click();
  const workspaceOption = pageB.locator('.workspace-list button', { hasText: wsName });
  await expect(workspaceOption).toContainText('VIEWER');
  await workspaceOption.click();

  await expect(pageB.locator('button.workspace-switcher')).toContainText(wsName);
  await pageB.getByRole('button', { name: /Universos/i }).click();
  await expect(pageB.locator('.breadcrumb')).toContainText('Bear Lore / Universos');
  await pageB.getByRole('button', { name: /Artefatos/i }).click();
  await expect(pageB.locator('.breadcrumb')).toContainText('Bear Lore / Artefatos');

  await ctxA.close();
  await ctxB.close();
});
