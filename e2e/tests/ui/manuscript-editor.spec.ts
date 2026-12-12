import { test, expect } from '@playwright/test';
import { registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('Manuscritos: rota, listagem, criação com autores/gênero, árvore estrutural, salvamento, modo foco e isolamento IndexedDB', async ({ browser }) => {
  test.setTimeout(600000);
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await registerSyntheticAccountB(pageA);
  const suffix = uniqueSuffix();

  // Workspace limpo para validar listagem vazia
  const wsRes = await pageA.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `E2E Manuscritos ${suffix}` },
  });
  expect(wsRes.status()).toBe(201);
  const ws = (await wsRes.json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { workspaceId: ws.id },
  })).status()).toBe(200);

  await pageA.reload();
  await pageA.getByRole('navigation', { name: 'Navegação principal' }).getByRole('button', { name: /Manuscritos/i }).click();
  await expect(pageA).toHaveURL(/\/manuscritos$/);
  await expect(pageA.getByText('Nenhum manuscrito neste workspace.')).toBeVisible();

  // Recarregamento direto na rota /manuscritos
  await pageA.reload();
  await expect(pageA).toHaveURL(/\/manuscritos$/);
  await expect(pageA.getByRole('heading', { name: 'Suas obras e manuscritos' })).toBeVisible();

  // Criação com validação de campos inválidos e múltiplos autores
  await pageA.getByRole('button', { name: '+ Novo' }).first().click();
  await pageA.getByRole('button', { name: 'Criar manuscrito' }).click();
  await expect(pageA.getByText('Informe o nome do manuscrito.')).toBeVisible();

  await pageA.getByLabel('Nome do manuscrito').fill(`Crônicas ${suffix}`);
  await pageA.getByLabel('Gênero').fill('Fantasia');
  await pageA.getByRole('textbox', { name: 'Autor 1' }).fill('Autor Um');
  await pageA.getByRole('button', { name: '+ Adicionar autor' }).click();
  await pageA.getByRole('textbox', { name: 'Autor 2' }).fill('Autor Dois');
  await pageA.getByRole('button', { name: 'Criar manuscrito' }).click();

  await expect(pageA).toHaveURL(/\/manuscritos\/[0-9a-f-]+$/);
  await expect(pageA.getByRole('heading', { name: `Crônicas ${suffix}` })).toBeVisible();

  // Campos técnicos não devem existir na UI
  await expect(pageA.getByLabel('ID da cena')).toHaveCount(0);
  await expect(pageA.getByLabel('Versão da cena')).toHaveCount(0);

  // Criar Parte e Capítulo (sem cena intermediária; escrita direto no capítulo)
  await pageA.getByRole('button', { name: '+ Parte' }).click();
  await pageA.getByRole('textbox', { name: 'Título', exact: true }).fill('Parte I');
  await pageA.getByRole('button', { name: 'Criar' }).click();
  await expect(pageA.getByRole('button', { name: '▾ Parte I' })).toBeVisible();

  await pageA.getByRole('button', { name: '+ Capítulo' }).click();
  await pageA.getByRole('textbox', { name: 'Título', exact: true }).fill('Capítulo 1');
  await pageA.getByRole('button', { name: 'Criar' }).click();
  await expect(pageA.getByLabel('Estrutura do manuscrito').getByRole('button', { name: 'Capítulo 1', exact: true })).toBeVisible();
  await expect(pageA.getByRole('button', { name: '+ Cena' })).toHaveCount(0);

  // UC-087: digitar e salvar com incremento interno de versão (apenas 1 botão Salvar no topo)
  await expect(pageA.getByRole('button', { name: 'Salvar' })).toHaveCount(1);
  const editor = pageA.getByRole('textbox', { name: 'Texto do capítulo' });
  await editor.fill(`Texto inicial ${suffix}`);
  await pageA.getByRole('button', { name: 'Sem recuo' }).click();
  await expect(editor.locator('p[data-indent="false"]')).toHaveCount(1);
  await pageA.getByRole('button', { name: 'Recuo na primeira linha' }).click();
  await expect(editor.locator('p[data-indent="false"]')).toHaveCount(0);

  // Estilo literário (Subtítulo) e Nota de rodapé
  await pageA.getByLabel('Estilo literário').selectOption('subtitle');
  await expect(editor.locator('p[data-literary-style="subtitle"]')).toHaveCount(1);
  await pageA.getByLabel('Estilo literário').selectOption('body');

  await pageA.getByRole('button', { name: 'Nota de rodapé' }).click();
  await pageA.getByLabel('Texto da nota de rodapé').fill('Referência histórica do capítulo.');
  await pageA.getByRole('button', { name: 'Inserir nota' }).click();
  await expect(pageA.getByLabel('Notas de rodapé')).toContainText('Referência histórica do capítulo.');

  // Configurações de página, margens e cabeçalho/rodapé (engrenagem ao lado de Salvar)
  await pageA.getByRole('button', { name: 'Configurações de página' }).click();
  await pageA.getByLabel('Formato da página').selectOption('16x23');
  await pageA.getByRole('tab', { name: 'Cabeçalho e Rodapé' }).click();
  await pageA.getByLabel('Prefixo da página').fill('Pág. ');
  await pageA.getByRole('button', { name: 'Aplicar' }).click();
  await expect(pageA.locator('.editor-status')).toContainText('16 × 23 cm');

  await expect(pageA.getByTestId('save-status')).toHaveText(/Salvo/, { timeout: 10000 });

  // Painel contextual pode expandir e fecha a estrutura para liberar espaço.
  const studio = pageA.locator('.manuscript-studio');
  const contextPanel = pageA.getByRole('complementary', { name: 'Painel contextual' });
  await contextPanel.getByRole('button', { name: 'Expandir painel contextual' }).click();
  await expect(studio).toHaveClass(/context-expanded/);
  await expect(studio.locator('.manuscript-tree')).toHaveCount(0);
  await expect(contextPanel.getByRole('button', { name: 'Restaurar largura do painel contextual' })).toHaveAttribute('aria-pressed', 'true');
  await expect(contextPanel).toHaveClass(/manuscript-context/);
  await pageA.getByRole('button', { name: 'Estrutura' }).click();
  await expect(studio).not.toHaveClass(/context-expanded/);
  await expect(studio.locator('.manuscript-tree')).toBeVisible();

  const largeText = Array.from({ length: 40 }, (_, i) => i === 0
    ? `Eduardo Di Lauro, conhecido como Gonzo, chegou à Rua da Aurora com a chave de prata. Marina Alves nasceu naquela manhã. ${suffix}`
    : `Parágrafo ${i + 1}: Texto extenso para validar salvamento acima de 4 KB no BFF ${suffix}.`).join('\n\n');
  await editor.fill(largeText);
  await pageA.getByRole('button', { name: 'Salvar' }).click();
  await expect(pageA.getByTestId('save-status')).toHaveText(/Salvo/, { timeout: 10000 });

  // Recarregar URL direta do manuscrito e confirmar que o conteúdo persistiu
  await pageA.reload();
  await expect(editor).toContainText(`Parágrafo 40: Texto extenso`);

  // Voltar à listagem e confirmar gênero, autores e quantidade de capítulos exibidos
  await pageA.getByRole('button', { name: '← Manuscritos' }).click();
  await expect(pageA).toHaveURL(/\/manuscritos$/);
  await expect(pageA.getByText('Fantasia')).toBeVisible();
  await expect(pageA.getByText('Autor Um, Autor Dois')).toBeVisible();
  await expect(pageA.locator('.work-card').first().locator('.work-chapters')).toContainText('1 capítulo');

  // Duplicar manuscrito com modal de confirmação e apagar a cópia com modal de confirmação
  await pageA.locator('.work-card').first().getByRole('button', { name: 'Duplicar' }).click();
  await expect(pageA.getByRole('dialog', { name: 'Duplicar manuscrito' })).toBeVisible();
  await pageA.getByRole('dialog', { name: 'Duplicar manuscrito' }).getByRole('button', { name: 'Duplicar manuscrito' }).click();
  const copyCard = pageA.locator('.work-card').filter({ hasText: '(cópia)' });
  await expect(copyCard).toBeVisible({ timeout: 10000 });
  await expect(copyCard.locator('.work-chapters')).toContainText('1 capítulo');
  await copyCard.getByRole('button', { name: 'Apagar' }).click();
  await expect(pageA.getByRole('dialog', { name: 'Apagar manuscrito' })).toBeVisible();
  await pageA.getByRole('dialog', { name: 'Apagar manuscrito' }).getByRole('button', { name: 'Apagar manuscrito' }).click();
  await expect(copyCard).toHaveCount(0);

  // Importar manuscrito (.txt) com detecção de capítulos, prévia e commit
  await pageA.getByRole('button', { name: 'Importar' }).first().click();
  const importDialog = pageA.getByRole('dialog', { name: 'Importar manuscrito' });
  await expect(importDialog).toBeVisible();
  await importDialog.locator('input[type="file"]').setInputFiles({
    name: `Manuscrito Importado ${suffix}.txt`,
    mimeType: 'text/plain',
    buffer: Buffer.from(
      'Capítulo 1 - A Chegada\n\nPrimeiro parágrafo importado com sucesso.\n\nCapítulo 2 - A Partida\n\nSegundo capítulo também importado.',
      'utf-8',
    ),
  });
  await importDialog.getByRole('button', { name: 'Analisar arquivo' }).click();
  await expect(importDialog.getByText(/2 capítulo\(s\)/)).toBeVisible({ timeout: 10000 });
  await importDialog.getByRole('button', { name: 'Confirmar importação' }).click();
  await expect(pageA).toHaveURL(/\/manuscritos\/[0-9a-f-]+$/, { timeout: 10000 });
  await expect(pageA.locator('.manuscript-tree')).toContainText('Capítulo 1 - A Chegada');
  await expect(pageA.locator('.manuscript-tree')).toContainText('Capítulo 2 - A Partida');
  await expect(pageA.locator('.tiptap')).toContainText('Primeiro parágrafo importado com sucesso.');

  // Excluir capítulo com modal de confirmação
  await pageA.locator('.tree-chapter-row').filter({ hasText: 'Capítulo 2 - A Partida' }).getByRole('button', { name: 'Excluir Capítulo 2 - A Partida' }).click({ force: true });
  await expect(pageA.getByRole('dialog', { name: 'Excluir capítulo' })).toBeVisible();
  await pageA.getByRole('dialog', { name: 'Excluir capítulo' }).getByRole('button', { name: 'Excluir capítulo' }).click();
  await expect(pageA.locator('.manuscript-tree')).not.toContainText('Capítulo 2 - A Partida');

  await pageA.getByRole('button', { name: '← Manuscritos' }).click();
  await pageA.locator('.work-card').filter({ hasText: `Crônicas ${suffix}` }).getByRole('button', { name: 'Abrir' }).click();
  await expect(editor).toContainText(`Parágrafo 40: Texto extenso`);

  // Edição inline do título da obra na barra lateral
  const renamedWorkTitle = `Crônicas Editadas ${suffix}`;
  await pageA.locator('.work-title-btn').click();
  await pageA.locator('.work-title-input').fill(renamedWorkTitle);
  await pageA.locator('.work-title-input').press('Enter');
  await expect(pageA.locator('.work-title-btn')).toHaveText(renamedWorkTitle);

  // Edição inline do título do capítulo (estilo Google Docs) + navegação entre capítulos
  const renamedTitle = `Capítulo Renomeado ${suffix}`;
  await pageA.locator('.chapter-title-btn').click();
  const titleInput = pageA.getByLabel('Nome do capítulo');
  await expect(titleInput).toBeVisible();
  await titleInput.fill(renamedTitle);
  await titleInput.press('Enter');
  await expect(pageA.locator('.chapter-title-btn')).toHaveText(renamedTitle);
  await expect(pageA.locator('.manuscript-tree')).toContainText(renamedTitle);

  // Criar segundo capítulo e validar botões de avançar/recuar ao lado do título
  await pageA.getByRole('button', { name: '+ Capítulo' }).click();
  await pageA.getByRole('textbox', { name: 'Título', exact: true }).fill(`Capítulo Dois ${suffix}`);
  await pageA.getByRole('button', { name: 'Criar' }).click();
  await expect(pageA.locator('.chapter-title-btn')).toHaveText(`Capítulo Dois ${suffix}`);
  await pageA.getByRole('button', { name: 'Capítulo anterior' }).click();
  await expect(pageA.locator('.chapter-title-btn')).toHaveText(renamedTitle);
  await pageA.getByRole('button', { name: 'Próximo capítulo' }).click();
  await expect(pageA.locator('.chapter-title-btn')).toHaveText(`Capítulo Dois ${suffix}`);
  await pageA.getByRole('button', { name: 'Capítulo anterior' }).click();

  // Contextualização sob demanda (capítulo + tudo) e conversa natural sobre o manuscrito
  await pageA.getByRole('tab', { name: 'Contexto IA' }).click();
  await expect(pageA.locator('.ai-status-pill')).toHaveText('Não contextualizado');
  await expect(pageA.getByRole('button', { name: 'Contextualizar tudo' })).toBeVisible();
  let heldContextPolls = 0;
  await pageA.route(/\/api\/works\/[^/]+\/contextualize-jobs\/[^/]+$/, async (route) => {
    if (route.request().method() === 'GET' && heldContextPolls < 2) {
      const queued = heldContextPolls++ === 0;
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ status: queued ? 'QUEUED' : 'RUNNING', totalChapters: 1, processedChapters: 0, updatedChapters: 0, skippedChapters: 0, currentChapterTitle: queued ? '' : 'Cena 1', errorMessage: '' }) });
      return;
    }
    await route.continue();
  });
  const workId = pageA.url().split('/').at(-1)!;
  const createJobResponse = pageA.waitForResponse((response) =>
    response.request().method() === 'POST' && /\/api\/works\/[^/]+\/contextualize-jobs$/.test(response.url()),
  );
  await pageA.getByRole('button', { name: 'Contextualizar capítulo' }).click();
  const initialJob = await (await createJobResponse).json() as { id: string; sectionId: string };
  const duplicateJobResponse = await pageA.request.post(`/api/works/${workId}/contextualize-jobs`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { sectionId: initialJob.sectionId, force: true },
  });
  expect(duplicateJobResponse.status()).toBe(202);
  expect(await duplicateJobResponse.json()).toMatchObject({ id: initialJob.id, reusedExistingJob: true });
  await expect(pageA.locator('.ai-progress-box')).toContainText('0/1 (0%)');
  await expect(pageA.locator('.ai-progress-box')).toContainText('Preparando contextualização...');
  await expect(pageA.locator('.ai-progress-box')).toContainText('Processando capítulo...');
  await expect(pageA.locator('.ai-progress-box')).not.toContainText('Cena 1');
  await pageA.unroute(/\/api\/works\/[^/]+\/contextualize-jobs\/[^/]+$/);
  await expect(pageA.locator('.ai-status-pill')).toHaveText('Contextualizado', { timeout: 180000 });
  await expect(pageA.locator('.ai-metrics-row')).toContainText('trechos');
  const chunkCategories = pageA.locator('.ai-chunk-type-list');
  await expect(chunkCategories).toContainText('Capítulo: 1');
  await expect(chunkCategories).toContainText('Parágrafo: 40');
  await expect(chunkCategories).toContainText('Evento:');
  await expect(chunkCategories).toContainText('Personagem:');
  await expect(chunkCategories).toContainText('Objeto:');
  await expect(chunkCategories).toContainText('Local:');
  const peopleBlock = pageA.locator('.ai-section-block').filter({ has: pageA.getByRole('heading', { name: 'Personagens' }) });
  await expect(peopleBlock).toContainText('Gonzo');
  await peopleBlock.getByRole('button', { name: 'Unificar Marina Alves' }).click();
  const mergeDialog = pageA.getByRole('dialog', { name: 'Unificar personagem' });
  await expect(mergeDialog).toBeVisible();
  await mergeDialog.getByLabel('Identidade principal').selectOption({ label: 'Eduardo Di Lauro' });
  await mergeDialog.getByRole('button', { name: 'Ver prévia' }).click();
  await expect(mergeDialog.locator('.merge-preview-summary')).toContainText('referências de chunks');
  await mergeDialog.getByRole('button', { name: 'Confirmar unificação' }).click();
  await expect(pageA.getByRole('status').filter({ hasText: 'Unificação concluída' })).toBeVisible();
  await expect(peopleBlock.getByRole('button', { name: /^Unificar/ })).toHaveCount(1);
  await pageA.getByRole('button', { name: 'Desfazer unificação' }).click();
  await expect(pageA.getByRole('status').filter({ hasText: 'Unificação desfeita' })).toBeVisible();
  await expect(peopleBlock.getByRole('button', { name: /^Unificar/ })).toHaveCount(2);

  await pageA.getByRole('tab', { name: 'Conteúdo' }).click();
  const contentPanel = pageA.locator('.manuscript-content-panel');
  await expect(contentPanel.getByRole('heading', { name: /Personagens/ })).toBeVisible();
  const eduardoContent = contentPanel.locator('details.manuscript-content-item:has(> summary > span:text-is("Eduardo Di Lauro"))');
  await eduardoContent.locator('summary').first().click();
  await expect(eduardoContent).toContainText(renamedTitle);
  await expect(eduardoContent.getByRole('button', { name: new RegExp(renamedTitle) })).toBeVisible();
  await pageA.getByRole('tab', { name: 'Contexto IA' }).click();
  await pageA.getByRole('button', { name: 'Contextualizar tudo' }).click();
  await expect(pageA.locator('.ai-context-body')).toContainText('Obra contextualizada:', { timeout: 180000 });

  await pageA.getByRole('tab', { name: 'Conversar' }).click();
  await pageA.getByLabel('Perguntar sobre o manuscrito').fill('O que acontece no Parágrafo 40?');
  await pageA.locator('.chat-composer').getByRole('button', { name: 'Enviar' }).click();
  await expect(pageA.locator('.chat-bubble.assistant:not(.thinking)').first()).toContainText(/parágrafo 40/i, { timeout: 45000 });
  await expect(pageA.locator('.chat-bubble.assistant:not(.thinking)').first()).not.toContainText('Chunk #');
  await expect(pageA.locator('.chat-source-chip').first()).toContainText('#40');

  const semanticResponse = await pageA.request.post(`/api/works/${workId}/chat`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { question: 'Que passagem aborda a persistência da prosa extensa na camada de servidor?', history: [] },
    timeout: 60000,
  });
  expect(semanticResponse.status()).toBe(200);
  const semanticPayload = await semanticResponse.json() as {
    sources: Array<{ source: string; sectionId: string }>;
  };
  expect(semanticPayload.sources.some((source) => source.source === 'semantic' && source.sectionId)).toBe(true);

  // UC-092: modo foco e painéis laterais opcionais dentro do modo foco
  await pageA.getByRole('button', { name: 'Modo foco' }).click();
  await expect(pageA.locator('.app-sidebar')).toBeHidden();
  await expect(pageA.locator('.manuscript-tree')).toBeHidden();
  await pageA.getByRole('button', { name: 'Estrutura' }).click();
  await expect(pageA.locator('.manuscript-tree')).toBeVisible();
  await pageA.getByRole('button', { name: 'Painel contextual' }).click();
  await expect(pageA.locator('.manuscript-context')).toBeVisible();
  await pageA.getByRole('button', { name: 'Sair do modo foco' }).click();
  await expect(pageA.locator('.app-sidebar')).toBeVisible();
  await expect(pageA.locator('.manuscript-tree')).toBeVisible();

  // UC-088: rascunho IndexedDB isolado por usuário quando falha o salvamento remoto
  await pageA.route('**/api/sections/*/content', (route) => {
    if (route.request().method() === 'PUT') {
      return route.abort();
    }
    return route.continue();
  });
  await editor.fill(`Rascunho privado de A ${suffix}`);
  await expect(pageA.getByTestId('save-status')).toHaveText(/Falha ao salvar/, { timeout: 10000 });
  await pageA.unroute('**/api/sections/*/content');

  await pageA.getByRole('button', { name: /menu do usuário/i }).click();
  await pageA.getByRole('button', { name: 'Sair da conta' }).click();
  await expect(pageA.getByRole('link', { name: /entrar/i })).toBeVisible();
  await pageA.context().clearCookies();

  await registerSyntheticAccountB(pageA);
  await pageA.getByRole('navigation', { name: 'Navegação principal' }).getByRole('button', { name: /Manuscritos/i }).click();
  await expect(pageA.getByTestId('draft-recovered')).toHaveCount(0);
  await expect(pageA.getByText(`Rascunho privado de A ${suffix}`)).toHaveCount(0);

  await ctxA.close();
});
