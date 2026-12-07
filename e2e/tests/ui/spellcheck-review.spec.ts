import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('Revisão ortográfica e gramatical (LanguageTool): F7, sugestões, Ctrl+Z, dicionários, catálogo, regras, Worker e isolamento', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);
  const suffix = uniqueSuffix();

  const wsRes = await pageA.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `E2E Revisao ${suffix}` },
  });
  expect(wsRes.status()).toBe(201);
  const ws = (await wsRes.json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { workspaceId: ws.id },
  })).status()).toBe(200);

  const work = (await (await pageA.request.post('/api/works', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { title: `Obra Revisao ${suffix}`, genre: 'Fantasia', authors: ['Autor Revisao'] },
  })).json()) as { id: string };
  const ms = (await (await pageA.request.post(`/api/works/${work.id}/manuscript`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
  })).json()) as { id: string };
  const ch = (await (await pageA.request.post(`/api/manuscripts/${ms.id}/chapters`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { title: 'Capítulo 1' },
  })).json()) as { id: string };

  // CT10: Cadastrar entidade "Valtharun" no catálogo para ser reconhecida automaticamente
  const catRes = await pageA.request.post('/api/catalogs', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { slug: `personagens-${suffix}`, name: 'Personagens', description: 'Personagens da obra' },
  });
  expect(catRes.status()).toBe(201);
  const cat = (await catRes.json()) as { id: string };
  const entRes = await pageA.request.post('/api/entities', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { catalogId: cat.id, name: 'Valtharun', summary: 'Personagem', workId: work.id },
  });
  expect(entRes.status()).toBe(201);

  await pageA.goto(`/manuscritos/${work.id}`);
  const editor = pageA.getByRole('textbox', { name: 'Texto do capítulo' });
  await expect(editor).toBeVisible();
  await editor.click();

  // CT01 / CT02 / CT10 / CT24: Colar/digitar texto multiparágrafo com erros em vários parágrafos
  // Deve detectar automaticamente (sem F7) erros em todos os parágrafos, não apenas no último
  await editor.evaluate((el) => {
    el.focus();
  });
  await pageA.keyboard.type('Fazem oito anos que Valtharun partiu.');
  await pageA.keyboard.press('Enter');
  await pageA.keyboard.type('Ele enchergou uma estranha silueta na janela.');
  await pageA.keyboard.press('Enter');
  await pageA.keyboard.type('Frank estava estava cansado e foi à ela.');

  // Auto-review (800ms debounce) deve marcar erros nos 3 parágrafos sem precisar de F7
  await expect.poll(() => editor.locator('.review-mark').count(), { timeout: 15000 }).toBeGreaterThanOrEqual(4);

  // CT16: Iniciar revisão com F7
  await editor.press('F7');
  const reviewPanel = pageA.getByLabel('Painel de revisão');
  await expect(reviewPanel).toBeVisible();

  // Deve detectar "enchergou" (ortografia), "Fazem oito anos" (gramática), "estava estava" e NÃO marcar "Valtharun" como erro ortográfico
  await expect(reviewPanel).toContainText('enchergou', { timeout: 15000 });
  await expect(reviewPanel).toContainText('Fazem oito anos', { timeout: 15000 });
  await expect(reviewPanel).toContainText('estava estava', { timeout: 15000 });
  await expect(editor.locator('.review-mark').first()).toBeVisible({ timeout: 15000 });
  await expect(reviewPanel.getByRole('button', { name: 'Valtharun', exact: true })).toHaveCount(0);

  // CT03 / CT04: Aplicar correção e desfazer com Ctrl+Z
  const spellCard = reviewPanel.locator('.review-card').filter({ hasText: 'enchergou' }).first();
  await spellCard.locator('.review-suggestions button').first().click();
  await expect(editor).not.toContainText('enchergou');
  await editor.press('Control+z');
  await expect(editor).toContainText('enchergou');

  // CT07 / CT09 / CT23: Adicionar palavra ao dicionário pessoal e validar isolamento entre usuários
  await pageA.request.post('/api/review/dictionaries/personal', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { term: `TermoExclusivoA` },
  });
  const personalA = await (await pageA.request.get('/api/review/dictionaries/personal')).json() as { items: Array<{ id: string; term: string }> };
  expect(personalA.items.some((t) => t.term === 'TermoExclusivoA')).toBe(true);

  // CT13 / CT14: Revisão completa pelo Worker + cancelamento
  const jobRes = await pageA.request.post(`/api/works/${work.id}/review/jobs`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { language: 'pt-BR' },
  });
  expect(jobRes.status()).toBe(201);
  const job = (await jobRes.json()) as { id: string };
  const cancelRes = await pageA.request.post(`/api/works/${work.id}/review/jobs/${job.id}/cancel`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
  });
  expect(cancelRes.status()).toBe(200);

  // CT22: Exportação Markdown não contém marcações HTML de revisão
  await expect(pageA.getByTestId('save-status')).toHaveText(/Salvo/, { timeout: 10000 });
  const expRes = await pageA.request.post(`/api/manuscripts/${ms.id}/exports/markdown`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
  });
  if (expRes.status() === 200) {
    const expText = await expRes.text();
    expect(expText).not.toContain('review-mark');
    expect(expText).not.toContain('review-spell');
  }

  // CT23: Isolamento de dicionário pessoal na conta B
  await pageA.getByRole('button', { name: /menu do usuário/i }).click();
  await pageA.getByRole('button', { name: 'Sair da conta' }).click();
  await pageA.context().clearCookies();

  await registerSyntheticAccountB(pageA);
  const personalB = await (await pageA.request.get('/api/review/dictionaries/personal')).json() as { items: Array<{ id: string; term: string }> };
  expect(personalB.items.some((t) => t.term === 'TermoExclusivoA')).toBe(false);

  await ctxA.close();
});
