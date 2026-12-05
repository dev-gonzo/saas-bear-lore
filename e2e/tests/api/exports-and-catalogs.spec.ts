import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-103/104: exportar manuscrito em PDF e EPUB estruturalmente válidos', async ({ page }) => {
  const accountA = await loginAccountA(page);
  const suffix = uniqueSuffix();

  const ws = (await (await page.request.post('/api/workspaces/personal', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { name: `E2E Export ${suffix}` } })).json()) as { id: string };
  expect((await page.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { workspaceId: ws.id } })).status()).toBe(200);

  const work = (await (await page.request.post('/api/works', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { title: `Obra Export ${suffix}` } })).json()) as { id: string };
  const ms = (await (await page.request.post(`/api/works/${work.id}/manuscript`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).json()) as { id: string };
  const ch = (await (await page.request.post(`/api/manuscripts/${ms.id}/chapters`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { title: 'Capítulo Export' } })).json()) as { id: string };
  const sc = (await (await page.request.post(`/api/chapters/${ch.id}/scenes`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { title: 'Cena Export' } })).json()) as { id: string; version: number };

  await page.request.put(`/api/scenes/${sc.id}/content`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { content: { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: `Texto exportado ${suffix}` }] }] }, expectedVersion: sc.version },
  });

  const pdfRes = await page.request.post('/api/exports/pdf', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { manuscriptId: ms.id } });
  expect(pdfRes.status()).toBe(200);
  const pdfBuf = Buffer.from(((await pdfRes.json()) as { contentBase64: string }).contentBase64, 'base64');
  const pdfText = pdfBuf.toString('utf8');
  expect(pdfText.startsWith('%PDF-1.4')).toBe(true);
  expect(pdfText).toContain(`Texto exportado ${suffix}`);
  expect(pdfText).toContain('%%EOF');

  const epubRes = await page.request.post('/api/exports/epub', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { manuscriptId: ms.id } });
  expect(epubRes.status()).toBe(200);
  const epubBuf = Buffer.from(((await epubRes.json()) as { contentBase64: string }).contentBase64, 'base64');
  expect(epubBuf.subarray(0, 2).toString('utf8')).toBe('PK');
  expect(epubBuf.toString('utf8')).toContain('application/epub+zip');
  expect(epubBuf.toString('utf8')).toContain('META-INF/container.xml');
  expect(epubBuf.toString('utf8')).toContain('OEBPS/content.opf');
  expect(epubBuf.toString('utf8')).toContain('OEBPS/chapter.xhtml');
  expect(epubBuf.toString('utf8')).toContain('OEBPS/nav.xhtml');
});

test('UC-105 a UC-122: catálogos, entidades homônimas, fatos tipados, aliases contextuais e menções', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const wsA = (await (await pageA.request.post('/api/workspaces/personal', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { name: `E2E Catalogs A ${suffix}` } })).json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { workspaceId: wsA.id } })).status()).toBe(200);

  const wsB = (await (await pageB.request.post('/api/workspaces/personal', { headers: { 'X-CSRF-Token': accountB.csrfToken }, data: { name: `E2E Catalogs B ${suffix}` } })).json()) as { id: string };
  expect((await pageB.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountB.csrfToken }, data: { workspaceId: wsB.id } })).status()).toBe(200);

  // UC-106 / UC-107: seed idempotente
  const seedList = (await (await pageA.request.get('/api/catalogs')).json()) as { items: Array<{ slug: string }> };
  expect(seedList.items.map((c) => c.slug)).toEqual(expect.arrayContaining(['personagens', 'lugares', 'objetos', 'organizacoes', 'eventos']));

  // UC-105: criar catálogo personalizado e rejeitar duplicado
  const catRes = await pageA.request.post('/api/catalogs', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { slug: `rituais-${suffix}`, name: `Rituais ${suffix}`, description: 'Catálogo customizado' },
  });
  expect(catRes.status()).toBe(201);
  const catalog = (await catRes.json()) as { id: string; version: number };

  expect(
    (
      await pageA.request.post('/api/catalogs', {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { slug: `rituais-dup-${suffix}`, name: `Rituais ${suffix}` },
      })
    ).status(),
  ).toBe(409);

  // UC-109: definir campo tipado NUMBER
  expect(
    (
      await pageA.request.post(`/api/catalogs/${catalog.id}/fields`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { fieldKey: 'idade', label: 'Idade', fieldType: 'NUMBER', required: false },
      })
    ).status(),
  ).toBe(201);

  // UC-110: criar duas entidades homônimas no mesmo catálogo
  const ent1 = (await (await pageA.request.post('/api/entities', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { catalogId: catalog.id, name: 'João Silva', summary: 'Viajante' } })).json()) as { id: string; version: number };
  const ent2 = (await (await pageA.request.post('/api/entities', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { catalogId: catalog.id, name: 'João Silva', summary: 'Ferreiro' } })).json()) as { id: string; version: number };
  expect(ent1.id).not.toBe(ent2.id);

  // UC-108: editar catálogo mantendo entidades vinculadas
  expect((await pageA.request.patch(`/api/catalogs/${catalog.id}`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { name: `Rituais Editado ${suffix}`, description: 'Atualizado', expectedVersion: catalog.version } })).status()).toBe(200);
  const entitiesAfterCatEdit = (await (await pageA.request.get(`/api/entities?catalogId=${catalog.id}`)).json()) as { items: Array<{ id: string }> };
  expect(entitiesAfterCatEdit.items.map((e) => e.id)).toEqual(expect.arrayContaining([ent1.id, ent2.id]));

  // UC-112: ID alheio não revela existência
  expect((await pageB.request.get(`/api/entities/${ent1.id}`)).status()).toBe(404);

  // UC-113: editar identidade preservando ID
  const ent1Patch = (await (await pageA.request.patch(`/api/entities/${ent1.id}`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { name: 'João Silva I', summary: 'Viajante do Norte', expectedVersion: ent1.version } })).json()) as { id: string; name: string };
  expect(ent1Patch.id).toBe(ent1.id);

  // UC-114 / UC-115: arquivar exclui da busca ativa e restaurar não duplica
  expect((await pageA.request.post(`/api/entities/${ent2.id}/archive`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(204);
  const activeEnts = (await (await pageA.request.get(`/api/entities?catalogId=${catalog.id}`)).json()) as { items: Array<{ id: string }> };
  expect(activeEnts.items.some((e) => e.id === ent2.id)).toBe(false);
  expect((await pageA.request.post(`/api/entities/${ent2.id}/restore`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(204);
  const restoredEnts = (await (await pageA.request.get(`/api/entities?catalogId=${catalog.id}`)).json()) as { items: Array<{ id: string }> };
  expect(restoredEnts.items.filter((e) => e.id === ent2.id)).toHaveLength(1);

  // UC-116 / UC-117: valor incompatível rejeitado, dois fatos conflitantes coexistem, correção registra autor
  expect((await pageA.request.post(`/api/entities/${ent1.id}/facts`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { fieldKey: 'idade', value: 'nao-e-numero' } })).status()).toBe(400);
  const fact1 = (await (await pageA.request.post(`/api/entities/${ent1.id}/facts`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { fieldKey: 'idade', value: 30, certainty: 'CONFIRMED' } })).json()) as { id: string; version: number };
  const fact2Res = await pageA.request.post(`/api/entities/${ent1.id}/facts`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { fieldKey: 'idade', value: 35, certainty: 'ALLEGED' } });
  expect(fact2Res.status()).toBe(201);

  const factCorrected = (await (await pageA.request.patch(`/api/facts/${fact1.id}`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { value: 31, reason: 'Acerto cronológico', expectedVersion: fact1.version } })).json()) as { correctedBy: string };
  expect(factCorrected.correctedBy).toBe(accountA.subject);

  // UC-118 / UC-119 / UC-120: aliases contextuais, busca ambígua e remoção
  await pageA.request.post(`/api/entities/${ent1.id}/aliases`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { alias: 'Edu' } });
  await pageA.request.post(`/api/entities/${ent1.id}/aliases`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { alias: 'Gonzo' } });
  const homonymAlias = (await (await pageA.request.post(`/api/entities/${ent2.id}/aliases`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { alias: 'Edu' } })).json()) as { id: string };

  const searchAmbiguous = (await (await pageA.request.get('/api/entities/search?q=Edu')).json()) as { items: Array<{ id: string }> };
  expect(searchAmbiguous.items.map((i) => i.id)).toEqual(expect.arrayContaining([ent1.id, ent2.id]));

  expect((await pageA.request.delete(`/api/aliases/${homonymAlias.id}`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(204);
  const searchAfterDelete = (await (await pageA.request.get('/api/entities/search?q=Edu')).json()) as { items: Array<{ id: string }> };
  expect(searchAfterDelete.items.map((i) => i.id)).toEqual([ent1.id]);

  // UC-121 / UC-122: vincular e corrigir menção em revisão exata
  const work = (await (await pageA.request.post('/api/works', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { title: `Obra Menções ${suffix}` } })).json()) as { id: string };
  const ms = (await (await pageA.request.post(`/api/works/${work.id}/manuscript`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).json()) as { id: string };
  const ch = (await (await pageA.request.post(`/api/manuscripts/${ms.id}/chapters`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { title: 'Cap' } })).json()) as { id: string };
  const sc = (await (await pageA.request.post(`/api/chapters/${ch.id}/scenes`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { title: 'Cena' } })).json()) as { id: string; version: number };
  await pageA.request.put(`/api/scenes/${sc.id}/content`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { content: { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'Edu entrou na taverna.' }] }] }, expectedVersion: sc.version },
  });

  const mention = (await (await pageA.request.post('/api/mentions', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { sectionId: sc.id, revisionNumber: 1, anchorFrom: 0, anchorTo: 3, surfaceText: 'Edu', entityId: ent1.id },
  })).json()) as { id: string };

  const mentionFixed = (await (await pageA.request.patch(`/api/mentions/${mention.id}`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { entityId: ent2.id },
  })).json()) as { entityId: string; previousEntityId: string };
  expect(mentionFixed).toMatchObject({ entityId: ent2.id, previousEntityId: ent1.id });

  await ctxA.close();
  await ctxB.close();
});
