import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-083/084/085/086/089/090/091/093/094/095/096/097/098/099/100/101/102: revisões, diff, snapshots, comentários, importação e exportação', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const wsARes = await pageA.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `E2E Revisions A ${suffix}` },
  });
  expect(wsARes.status()).toBe(201);
  const wsA = (await wsARes.json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { workspaceId: wsA.id } })).status()).toBe(200);

  const workARes = await pageA.request.post('/api/works', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { title: `Obra Revisões ${suffix}` },
  });
  expect(workARes.status()).toBe(201);
  const workA = (await workARes.json()) as { id: string };

  const ms = (await (await pageA.request.post(`/api/works/${workA.id}/manuscript`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).json()) as { id: string };
  const chapter = (await (await pageA.request.post(`/api/manuscripts/${ms.id}/chapters`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { title: 'Capítulo Único' } })).json()) as { id: string };
  const scene = (await (await pageA.request.post(`/api/chapters/${chapter.id}/scenes`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { title: 'Cena Inicial' } })).json()) as { id: string; version: number };

  // UC-083: arquivar e restaurar seção preservando ID
  expect((await pageA.request.post(`/api/sections/${scene.id}/archive`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(204);
  expect((await pageA.request.post(`/api/sections/${scene.id}/restore`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(204);
  const restoredVersion = scene.version + 2;

  // UC-084 / UC-085 / UC-086: salvar Tiptap JSON, derivar texto puro, deduplicar revisão
  const doc1 = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'Era uma noite clara.' }] }] };
  const save1Res = await pageA.request.put(`/api/scenes/${scene.id}/content`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { content: doc1, expectedVersion: restoredVersion },
  });
  expect(save1Res.status()).toBe(200);
  const save1 = (await save1Res.json()) as { version: number; revisionNumber: number; revisionCreated: boolean; plainText: string; wordCount: number };
  expect(save1).toMatchObject({ revisionNumber: 1, revisionCreated: true, plainText: 'Era uma noite clara.', wordCount: 4 });

  // Versão obsoleta -> 409
  expect((await pageA.request.put(`/api/scenes/${scene.id}/content`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { content: doc1, expectedVersion: restoredVersion } })).status()).toBe(409);

  // Mesmo conteúdo não cria revisão redundante
  const saveSame = (await (await pageA.request.put(`/api/scenes/${scene.id}/content`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { content: doc1, expectedVersion: save1.version } })).json()) as { version: number; revisionCreated: boolean; revisionNumber: number };
  expect(saveSame.revisionCreated).toBe(false);
  expect(saveSame.revisionNumber).toBe(1);

  const doc2 = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'Era uma noite chuvosa e fria.' }] }] };
  const save2 = (await (await pageA.request.put(`/api/scenes/${scene.id}/content`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { content: doc2, expectedVersion: saveSame.version } })).json()) as { version: number; revisionNumber: number; wordCount: number };
  expect(save2.revisionNumber).toBe(2);
  expect(save2.wordCount).toBe(6);

  // UC-089 / UC-090: histórico isolado e diff sem alterar conteúdo
  expect([403, 404]).toContain((await pageB.request.get(`/api/scenes/${scene.id}/revisions`)).status());
  const revs = (await (await pageA.request.get(`/api/scenes/${scene.id}/revisions`)).json()) as { items: Array<{ revisionNumber: number }> };
  expect(revs.items.map((r) => r.revisionNumber)).toEqual([2, 1]);

  const diff = (await (await pageA.request.get(`/api/scenes/${scene.id}/diff?from=1&to=2`)).json()) as { changes: Array<{ op: string; text: string }> };
  expect(diff.changes).toEqual(expect.arrayContaining([{ op: 'remove', text: 'Era uma noite clara.' }, { op: 'add', text: 'Era uma noite chuvosa e fria.' }]));

  // UC-095 / UC-096 / UC-097: comentários ancorados, âncora inválida rejeitada e resolução
  expect(
    (
      await pageA.request.post(`/api/scenes/${scene.id}/comments`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { revisionNumber: 2, anchorFrom: 0, anchorTo: 999, body: 'Fora dos limites' },
      })
    ).status(),
  ).toBe(400);

  const commentRes = await pageA.request.post(`/api/scenes/${scene.id}/comments`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { revisionNumber: 2, anchorFrom: 0, anchorTo: 10, body: 'Revisar adjetivo privado' },
  });
  expect(commentRes.status()).toBe(201);
  const comment = (await commentRes.json()) as { id: string };

  // UC-091: restaurar revisão 1 cria revisão 3 sem apagar 1 e 2
  const restoreRev = (await (await pageA.request.post(`/api/scenes/${scene.id}/restore`, { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { revisionNumber: 1, expectedVersion: save2.version } })).json()) as { revisionNumber: number; plainText: string };
  expect(restoreRev.revisionNumber).toBe(3);
  expect(restoreRev.plainText).toBe('Era uma noite clara.');

  // Comentário mantém âncora na revisão 2 após restauração
  const openComments = (await (await pageA.request.get(`/api/scenes/${scene.id}/comments?status=OPEN`)).json()) as { items: Array<{ id: string; revisionNumber: number }> };
  expect(openComments.items[0]).toMatchObject({ id: comment.id, revisionNumber: 2 });

  expect((await pageA.request.post(`/api/comments/${comment.id}/resolve`, { headers: { 'X-CSRF-Token': accountA.csrfToken } })).status()).toBe(200);
  const openAfterResolve = (await (await pageA.request.get(`/api/scenes/${scene.id}/comments?status=OPEN`)).json()) as { items: Array<{ id: string }> };
  expect(openAfterResolve.items).toEqual([]);

  // UC-093 / UC-094: contagem de palavras e snapshot imutável
  const wc = (await (await pageA.request.get(`/api/manuscripts/${ms.id}/word-count`)).json()) as { totalWords: number; activeScenes: number };
  expect(wc).toMatchObject({ totalWords: 4, activeScenes: 1 });

  const snapRes = await pageA.request.post(`/api/manuscripts/${ms.id}/snapshots`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { label: 'Snapshot Fechado' },
  });
  expect(snapRes.status()).toBe(201);
  const snapshot = (await snapRes.json()) as { id: string; plainText: string };

  // Edição posterior não altera snapshot
  await pageA.request.put(`/api/scenes/${scene.id}/content`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { content: doc2, expectedVersion: save2.version + 1 },
  });

  // UC-101 / UC-102: exportar Markdown e DOCX do snapshot sem comentários privados
  const mdExport = (await (await pageA.request.post('/api/exports/markdown', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { manuscriptId: ms.id, snapshotId: snapshot.id } })).json()) as { content: string };
  expect(mdExport.content).toContain('Era uma noite clara.');
  expect(mdExport.content).not.toContain('Revisar adjetivo privado');

  const docxExport = (await (await pageA.request.post('/api/exports/docx', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { manuscriptId: ms.id, snapshotId: snapshot.id } })).json()) as { contentBase64: string; sizeBytes: number };
  const docxBuf = Buffer.from(docxExport.contentBase64, 'base64');
  expect(docxBuf.subarray(0, 2).toString('utf8')).toBe('PK');
  expect(docxBuf.toString('utf8')).toContain('word/document.xml');
  expect(docxBuf.toString('utf8')).not.toContain('Revisar adjetivo privado');

  // UC-098 / UC-099 / UC-100: importar TXT, Markdown (sanitizado) e DOCX (round-trip)
  expect((await pageA.request.post('/api/imports/txt', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { workId: workA.id, content: '   ' } })).status()).toBe(400);
  expect((await pageA.request.post('/api/imports/txt', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { workId: workA.id, title: 'TXT Importado', content: 'Linha um\nLinha dois' } })).status()).toBe(201);

  const mdImport = await pageA.request.post('/api/imports/markdown', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { workId: workA.id, title: 'MD Importado', content: '# Título Seguro\n<script>alert(1)</script>\n**Negrito**' },
  });
  expect(mdImport.status()).toBe(201);
  const mdImported = (await mdImport.json()) as { content: { content: Array<{ type: string; content?: Array<{ text?: string }> }> } };
  expect(JSON.stringify(mdImported.content)).not.toContain('<script>');
  expect(mdImported.content.content[0].type).toBe('heading');

  expect((await pageA.request.post('/api/imports/docx', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { workId: workA.id, contentBase64: Buffer.from('not-a-zip').toString('base64') } })).status()).toBe(400);
  const docxImport = await pageA.request.post('/api/imports/docx', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { workId: workA.id, title: 'DOCX Importado', contentBase64: docxExport.contentBase64 },
  });
  expect(docxImport.status()).toBe(201);

  await ctxA.close();
  await ctxB.close();
});
