import { test, expect } from '@playwright/test';
import { loginAccountA, uniqueSuffix } from '../../fixtures/auth';

test('UC-276 / UC-277 / UC-271: travessão pelo botão, atalhos ABNT2 (incluindo ¥), desfazer/refazer, foco e layout móvel', async ({ page }) => {
  const account = await loginAccountA(page);
  const suffix = uniqueSuffix();

  const wsRes = await page.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { name: `E2E Travessao ${suffix}` },
  });
  expect(wsRes.status()).toBe(201);
  const ws = (await wsRes.json()) as { id: string };
  expect((await page.request.put('/api/session/workspace', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { workspaceId: ws.id },
  })).status()).toBe(200);

  const work = (await (await page.request.post('/api/works', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { title: `Obra Travessao ${suffix}`, genre: 'Ficção', authors: ['Autor Teste'] },
  })).json()) as { id: string };
  const ms = (await (await page.request.post(`/api/works/${work.id}/manuscript`, {
    headers: { 'X-CSRF-Token': account.csrfToken },
  })).json()) as { id: string };
  const ch = (await (await page.request.post(`/api/manuscripts/${ms.id}/chapters`, {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { title: 'Capítulo 1' },
  })).json()) as { id: string };

  await page.goto(`/manuscritos/${work.id}`);
  const editor = page.getByRole('textbox', { name: 'Texto do capítulo' });
  await expect(editor).toBeVisible();
  await editor.click();
  await editor.fill('Olá ');

  // UC-276: Click toolbar button inserts U+2014 once
  await page.getByTestId('insert-emdash-btn').click();
  await expect(editor).toHaveText('Olá \u2014');

  // UC-277: Shortcut Ctrl+Alt+- inserts U+2014 once inside editor
  await editor.press('Control+Alt+Minus');
  await expect(editor).toHaveText('Olá \u2014\u2014');

  // Shift+Alt+- is the requested ABNT2 alternative
  await editor.press('Shift+Alt+Minus');
  await expect(editor).toHaveText('Olá \u2014\u2014\u2014');

  // Teclados ABNT2 podem expor Ctrl+Alt+- como AltGr + ¥ (IntlYen)
  await editor.focus();
  await editor.evaluate((node) => node.dispatchEvent(new KeyboardEvent('keydown', {
    key: '¥', code: 'IntlYen', ctrlKey: true, altKey: true, bubbles: true, cancelable: true,
  })));
  await expect(editor).toHaveText('Olá \u2014\u2014\u2014\u2014');

  // Preservar desfazer/refazer (aguarda nova janela de histórico do ProseMirror)
  await page.waitForTimeout(550);
  await editor.press('Control+Alt+Minus');
  await expect(editor).toHaveText('Olá \u2014\u2014\u2014\u2014\u2014');
  await editor.press('Control+z');
  await expect(editor).toHaveText('Olá \u2014\u2014\u2014\u2014');
  await editor.press('Control+y');
  await expect(editor).toHaveText('Olá \u2014\u2014\u2014\u2014\u2014');

  // Garantir que o atalho só atue com o editor focado
  const notes = page.getByLabel('Notas privadas do capítulo');
  await notes.click();
  await page.keyboard.press('Control+Alt+Minus');
  await expect(editor).toHaveText('Olá \u2014\u2014\u2014\u2014\u2014');

  // Controle de zoom da página
  const zoomResetBtn = page.getByRole('button', { name: 'Redefinir zoom para 100%' });
  await expect(zoomResetBtn).toHaveText('100%');
  await page.getByRole('button', { name: 'Aumentar zoom' }).click();
  await expect(zoomResetBtn).toHaveText('110%');
  await page.getByRole('button', { name: 'Diminuir zoom' }).click();
  await expect(zoomResetBtn).toHaveText('100%');

  // Modo foco: oculta menu sem deixar espaço lateral e centraliza a página
  await page.getByRole('button', { name: 'Modo foco' }).click();
  await expect(page.locator('.app-shell')).toHaveClass(/focus-mode/);
  const focusMetrics = await page.evaluate(() => {
    const main = document.querySelector('.app-main') as HTMLElement;
    const paper = document.querySelector('.editor-paper') as HTMLElement;
    const rect = paper.getBoundingClientRect();
    return {
      marginLeft: getComputedStyle(main).marginLeft,
      paperLeft: rect.left,
      paperRightGap: window.innerWidth - rect.right,
    };
  });
  expect(focusMetrics.marginLeft).toBe('0px');
  expect(Math.abs(focusMetrics.paperLeft - focusMetrics.paperRightGap)).toBeLessThanOrEqual(2);
  await page.getByRole('button', { name: 'Sair do modo foco' }).click();
  await expect(page.locator('.app-shell')).not.toHaveClass(/focus-mode/);

  // UC-271: Mobile viewport has no horizontal overflow
  await page.setViewportSize({ width: 390, height: 844 });
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);
  expect(overflow).toBe(false);
});
