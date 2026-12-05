import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-087/088/092: autosave, rascunho IndexedDB isolado por usuário e modo de foco', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);
  const suffix = uniqueSuffix();

  const wsRes = await pageA.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `E2E Editor ${suffix}` },
  });
  expect(wsRes.status()).toBe(201);
  const ws = (await wsRes.json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { workspaceId: ws.id } })).status()).toBe(200);

  const work = (await (await pageA.request.post('/api/works', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { title: `Obra Editor ${suffix}` } })).json()) as { id: string };
  const ms = (await (await pageA.request.post(`/api/works/${work.id}/manuscript`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).json()) as { id: string };
  const ch = (await (await pageA.request.post(`/api/manuscripts/${ms.id}/chapters`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { title: 'Cap 1' } })).json()) as { id: string };
  const scene = (await (await pageA.request.post(`/api/chapters/${ch.id}/scenes`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { title: 'Cena 1' } })).json()) as { id: string; version: number };

  // UC-087: abrir editor de manuscritos e digitar rapidamente
  await pageA.getByRole('button', { name: /Manuscritos/i }).click();
  await pageA.getByLabel('ID da cena').fill(scene.id);
  await pageA.getByLabel('Versão da cena').fill(String(scene.version));

  const textarea = pageA.getByLabel('Texto da cena');
  await textarea.fill(`Texto inicial ${suffix}`);
  await textarea.fill(`Texto final rápido ${suffix}`);
  await expect(pageA.getByTestId('save-status')).toHaveText('Salvo', { timeout: 10000 });

  // UC-092: ativar e sair do modo foco preservando layout e texto
  await pageA.getByRole('button', { name: 'Modo foco' }).click();
  await expect(pageA.locator('.app-sidebar')).toBeHidden();
  await pageA.getByRole('button', { name: 'Sair do modo foco' }).click();
  await expect(pageA.locator('.app-sidebar')).toBeVisible();
  await expect(textarea).toHaveValue(`Texto final rápido ${suffix}`);

  // UC-088: rascunho IndexedDB da conta A não aparece após troca para conta B no mesmo navegador
  await pageA.getByLabel('ID da cena').fill('00000000-0000-4000-8000-000000000099');
  await textarea.fill(`Rascunho privado de A ${suffix}`);
  await pageA.getByRole('button', { name: /menu do usuário/i }).click();
  await pageA.getByRole('button', { name: 'Sair da conta' }).click();
  await expect(pageA.getByRole('link', { name: /entrar/i })).toBeVisible();
  await pageA.context().clearCookies();

  await registerSyntheticAccountB(pageA);
  await pageA.getByRole('button', { name: /Manuscritos/i }).click();
  await pageA.getByLabel('ID da cena').fill('00000000-0000-4000-8000-000000000099');
  await expect(pageA.getByTestId('draft-recovered')).toHaveCount(0);
  await expect(pageA.getByLabel('Texto da cena')).toHaveValue('');

  await ctxA.close();
});
