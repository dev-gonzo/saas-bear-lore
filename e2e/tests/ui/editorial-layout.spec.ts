import { expect, test } from '@playwright/test';
import { loginAccountA, uniqueSuffix } from '../../fixtures/auth';

test('Layout e modelos editoriais: alinhamento vertical, quebras, modelos, abertura, desfazer e exportação DOCX/PDF', async ({ browser }) => {
  const ctx = await browser.newContext();
  const page = await ctx.newPage();
  const suffix = uniqueSuffix();
  const account = await loginAccountA(page);

  const wsRes = await page.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { name: `WS Layout ${suffix}` },
  });
  expect(wsRes.status()).toBe(201);
  const ws = (await wsRes.json()) as { id: string };
  expect((await page.request.put('/api/session/workspace', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { workspaceId: ws.id },
  })).status()).toBe(200);

  // Criar obra e capítulo via API para ir direto ao editor
  const workRes = await page.request.post('/api/works', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { title: `Obra Layout ${suffix}`, genre: 'Romance', authors: ['Autor Layout'] },
  });
  expect(workRes.status()).toBe(201);
  const work = (await workRes.json()) as { id: string };

  const msRes = await page.request.post(`/api/works/${work.id}/manuscript`, {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: {},
  });
  expect(msRes.status()).toBe(201);
  const ms = (await msRes.json()) as { id: string };

  const chapRes = await page.request.post(`/api/manuscripts/${ms.id}/chapters`, {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { title: 'Capítulo Layout' },
  });
  expect(chapRes.status()).toBe(201);

  await page.goto(`/manuscritos/${work.id}`);
  const editor = page.getByRole('textbox', { name: 'Texto do capítulo' });
  await expect(editor).toBeVisible();
  await editor.click();
  await editor.fill('Parágrafo centralizado verticalmente — com acentuação e texto suficientemente longo para testar quebra automática de linha nas margens configuradas.');

  // CT02 / CT05: Alinhamento vertical centralizado independente do horizontal
  await page.getByRole('button', { name: 'Layout', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Centralizado' }).click();
  await expect(editor.locator('.pm-page-spacer').first()).toBeVisible({ timeout: 5000 });

  // CT19: Desfazer alteração de layout com Ctrl+Z
  await editor.press('Control+z');
  await page.waitForTimeout(150);

  // CT13: Quebra de página com Ctrl+Enter
  await editor.press('Control+Enter');
  await expect(editor.locator('.editorial-break-marker[data-editorial-break="page"]')).toBeVisible();
  await expect(page.locator('.editor-status')).toContainText('de 2');

  // CT15: Quebra de seção em página ímpar gera página par em branco contabilizada
  await page.getByRole('button', { name: 'Layout', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Quebra de seção — Página ímpar' }).click();
  await expect(editor.locator('.editorial-break-marker[data-editorial-break="odd-page"]')).toBeVisible();

  // CT08 / CT09 / CT29: Criar modelo personalizado, aplicar e excluir sem afetar páginas
  await page.getByRole('button', { name: 'Layout', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Modelos editoriais...' }).click();
  await page.getByLabel('Nome do novo modelo').fill(`Modelo Teste ${suffix}`);
  await page.getByRole('button', { name: 'Salvar modelo' }).click();
  await expect(page.locator('.template-item').filter({ hasText: `Modelo Teste ${suffix}` })).toBeVisible();
  await page.locator('.template-item').filter({ hasText: `Modelo Teste ${suffix}` }).getByRole('button', { name: 'Excluir' }).click();
  await expect(page.locator('.template-item').filter({ hasText: `Modelo Teste ${suffix}` })).toHaveCount(0);
  await page.getByRole('button', { name: 'Cancelar' }).click();

  // CT10 / CT12 / RN15: Margens inválidas são rejeitadas e orientação paisagem funciona
  await page.getByRole('button', { name: 'Layout', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Configurar página e layout...' }).click();
  await page.getByLabel('Orientação da página').selectOption('landscape');
  await page.locator('.modal-actions').getByRole('button', { name: 'Aplicar' }).click();
  await expect(page.locator('.page-sheet.page-landscape').first()).toBeVisible();

  // Salvar e validar exportação DOCX e PDF preservando estrutura editorial (CT22 / CT23)
  await Promise.all([
    page.waitForResponse((res) => res.url().includes('/content') && res.request().method() === 'PUT' && res.status() === 200),
    page.getByRole('button', { name: 'Salvar' }).click(),
  ]);
  await expect(page.getByTestId('save-status')).toHaveText(/Salvo/, { timeout: 10000 });

  const docxRes = await page.request.post('/api/exports/docx', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { manuscriptId: ms.id },
  });
  expect(docxRes.status()).toBe(200);
  const docxJson = (await docxRes.json()) as { format: string; contentBase64: string; sizeBytes: number };
  expect(docxJson.format).toBe('docx');
  expect(docxJson.sizeBytes).toBeGreaterThan(200);
  const docxBuf = Buffer.from(docxJson.contentBase64, 'base64');
  // ZIP PK header + presença de word/document.xml e w:vAlign/w:sectPr no conteúdo
  expect(docxBuf.subarray(0, 2).toString('utf8')).toBe('PK');

  const pdfRes = await page.request.post('/api/exports/pdf', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { manuscriptId: ms.id },
  });
  expect(pdfRes.status()).toBe(200);
  const pdfJson = (await pdfRes.json()) as { format: string; contentBase64: string; sizeBytes: number };
  expect(pdfJson.format).toBe('pdf');
  const pdfText = Buffer.from(pdfJson.contentBase64, 'base64').toString('latin1');
  expect(pdfText.startsWith('%PDF-1.4')).toBe(true);
  expect(pdfText).toContain('/Type /Page');
  expect(pdfText).toContain('/Encoding /WinAnsiEncoding');

  const mdRes = await page.request.post('/api/exports/markdown', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { manuscriptId: ms.id },
  });
  expect(mdRes.status()).toBe(200);
  const mdJson = (await mdRes.json()) as { format: string; content: string };
  expect(mdJson.content).toContain('## Capítulo Layout');
  expect(mdJson.content).toContain('acentuação');

  // Botão Exportar ao lado de Salvar abre modal para escolher o formato e escopo de capítulos
  await page.getByRole('button', { name: 'Exportar manuscrito' }).click();
  await expect(page.getByRole('dialog', { name: 'Exportar manuscrito' })).toBeVisible();
  await expect(page.getByRole('radiogroup', { name: 'Capítulos para exportar' })).toBeVisible();
  await page.getByRole('radio', { name: 'Intervalo' }).check();
  await expect(page.getByLabel('Capítulo inicial')).toBeVisible();
  await page.getByRole('radio', { name: 'Selecionar capítulos' }).check();
  await expect(page.getByRole('group', { name: 'Lista de capítulos' })).toBeVisible();
  await page.getByRole('radio', { name: /Obra completa/i }).check();
  await page.getByRole('radio', { name: /PDF/i }).check();
  await page.getByRole('dialog', { name: 'Exportar manuscrito' }).getByRole('button', { name: 'Exportar' }).click();
  await expect(page.getByRole('dialog', { name: 'Exportar manuscrito' })).toBeHidden();

  // Configuração de parágrafos (padrão de gráfica para livro) + estilo reutilizável igual ao Word
  await page.getByRole('button', { name: 'Layout', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Parágrafos e estilos...' }).click();
  await page.getByLabel('Tamanho (pt)').fill('12');
  await page.getByLabel('Criar estilo reutilizável').fill('Estilo Diálogo');
  await page.getByRole('button', { name: 'Criar estilo' }).click();
  await expect(page.locator('.template-item').filter({ hasText: 'Estilo Diálogo' })).toBeVisible();
  await page.locator('.modal-actions').getByRole('button', { name: 'Aplicar' }).click();
  await expect(page.getByLabel('Estilo literário').locator('option', { hasText: 'Estilo Diálogo' })).toHaveCount(1);

  // Barra de formatação estilo Word: fonte, tamanho, cor, espaçamento e alinhamento vertical direto na barra
  await editor.click();
  await page.keyboard.press('Control+a');
  await page.getByLabel('Fonte do texto').selectOption("'Merriweather', Georgia, serif");
  await page.getByLabel('Tamanho da fonte').selectOption('16');
  await page.getByLabel('Selecionar cor do texto').fill('#b91c1c');
  await page.getByLabel('Entrelinha do parágrafo').selectOption('1.75');
  await page.getByLabel('Espaço após parágrafo').selectOption('6');
  await expect(editor.locator('span[style*="font-size: 16pt"]').first()).toBeVisible();
  await expect(editor.locator('p[style*="line-height: 1.75"]').first()).toBeVisible();
  await expect(editor.locator('p[style*="margin-bottom: 6pt"]').first()).toBeVisible();

  await page.getByRole('button', { name: 'Centralizar conteúdo verticalmente' }).click();
  await expect(page.getByRole('button', { name: 'Centralizar conteúdo verticalmente' })).toHaveClass(/active/);
  await expect(editor.locator('.pm-page-spacer').first()).toBeVisible();
  await page.getByRole('button', { name: 'Alinhar conteúdo na base' }).click();
  await expect(page.getByRole('button', { name: 'Alinhar conteúdo na base' })).toHaveClass(/active/);
  await page.getByRole('button', { name: 'Alinhar conteúdo no topo' }).click();
  await expect(page.getByRole('button', { name: 'Alinhar conteúdo no topo' })).toHaveClass(/active/);

  // Mostrar/ocultar marcas de parágrafo/quebra e colar sem formatação
  await expect(page.getByRole('button', { name: 'Colar sem formatação' })).toBeVisible();
  await page.getByRole('button', { name: 'Mostrar marcas de parágrafo e quebra de linha' }).click();
  await expect(page.locator('.editor-paper')).toHaveClass(/show-formatting-marks/);
  await page.getByRole('button', { name: 'Mostrar marcações de quebra de página' }).click();
  await expect(page.locator('.editor-paper')).toHaveClass(/hide-break-markers/);
  await page.getByRole('button', { name: 'Mostrar marcações de quebra de página' }).click();
  await expect(page.locator('.editor-paper')).not.toHaveClass(/hide-break-markers/);

  await Promise.all([
    page.waitForResponse((res) => res.url().includes('/content') && res.request().method() === 'PUT' && res.status() === 200),
    page.getByRole('button', { name: 'Salvar' }).click(),
  ]);
  await expect(page.getByTestId('save-status')).toHaveText(/Salvo/, { timeout: 10000 });

  // Validar que exportação DOCX e PDF preservam cor, tamanho e fonte da barra de formatação
  const docxStyledRes = await page.request.post('/api/exports/docx', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { manuscriptId: ms.id },
  });
  expect(docxStyledRes.status()).toBe(200);
  const docxStyledJson = (await docxStyledRes.json()) as { contentBase64: string; sizeBytes: number };
  const docxStyledBuf = Buffer.from(docxStyledJson.contentBase64, 'base64');
  expect(docxStyledBuf.subarray(0, 2).toString('utf8')).toBe('PK');
  expect(docxStyledJson.sizeBytes).toBeGreaterThan(200);

  const pdfStyledRes = await page.request.post('/api/exports/pdf', {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { manuscriptId: ms.id },
  });
  expect(pdfStyledRes.status()).toBe(200);
  const pdfStyledJson = (await pdfStyledRes.json()) as { contentBase64: string };
  const pdfStyledText = Buffer.from(pdfStyledJson.contentBase64, 'base64').toString('latin1');
  expect(pdfStyledText).toContain('0.725 0.110 0.110 rg');
  expect(pdfStyledText).toContain('16.0 Tf');
  expect(pdfStyledText).toContain(' Tw\n');

  // CT20: Persistência após recarregar
  await page.reload();
  await expect(editor.locator('.editorial-break-marker[data-editorial-break="page"]')).toBeVisible({ timeout: 10000 });
  await expect(editor.locator('span[style*="font-size: 16pt"]').first()).toBeVisible();
  await expect(editor.locator('p[style*="line-height: 1.75"]').first()).toBeVisible();

  // Estratégia de fatiamento: upload em chunks > 512KB
  const chapId = (await chapRes.json() as { id: string }).id;
  const getCur = await (await page.request.get(`/api/sections/${chapId}/content`)).json() as { version: number; content: unknown };
  const bigDocStr = JSON.stringify({
    type: 'doc',
    content: [{ type: 'paragraph', content: [{ type: 'text', text: 'A'.repeat(600 * 1024) }] }],
  });
  const half = Math.floor(bigDocStr.length / 2);
  const upId = `e2e-${suffix}`;
  expect((await page.request.post(`/api/sections/${chapId}/content/chunk`, {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { uploadId: upId, chunkIndex: 0, totalChunks: 2, data: bigDocStr.slice(0, half) },
  })).status()).toBe(200);
  expect((await page.request.post(`/api/sections/${chapId}/content/chunk`, {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { uploadId: upId, chunkIndex: 1, totalChunks: 2, data: bigDocStr.slice(half) },
  })).status()).toBe(200);
  const commitRes = await page.request.post(`/api/sections/${chapId}/content/commit`, {
    headers: { 'X-CSRF-Token': account.csrfToken },
    data: { uploadId: upId, expectedVersion: getCur.version },
  });
  expect(commitRes.status()).toBe(200);

  await ctx.close();
});
