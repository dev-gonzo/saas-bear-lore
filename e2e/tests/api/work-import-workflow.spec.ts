import { expect, test } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test.describe('Work import preview, chapter boundaries, atomic commit & local OCR (UC-283..286)', () => {
  test('previews import without creating work, edits chapter boundaries, commits idempotently, and isolates tenants', async ({
    browser,
    page,
  }) => {
    const suffix = uniqueSuffix();
    const sessionA = await loginAccountA(page);
    const headersA = { 'X-CSRF-Token': sessionA.csrfToken };

    const wsARes = await page.request.post('/api/workspaces/personal', {
      headers: headersA,
      data: { name: `E2E Import A ${suffix}` },
    });
    expect(wsARes.status()).toBe(201);
    const wsA = (await wsARes.json()) as { id: string };
    expect(
      (
        await page.request.put('/api/session/workspace', {
          headers: headersA,
          data: { workspaceId: wsA.id },
        })
      ).status(),
    ).toBe(200);

    const worksBeforeRes = await page.request.get('/api/works');
    expect(worksBeforeRes.status()).toBe(200);
    const worksBefore = (await worksBeforeRes.json()) as { items?: Array<{ id: string }> };
    const countBefore = (worksBefore.items ?? []).length;

    const previewRes = await page.request.post('/api/imports/previews', {
      headers: headersA,
      data: {
        proposedTitle: `Obra Importada ${suffix}`,
        blocks: [
          { blockId: 'b1', page: 1, text: 'Capitulo 1: A Chegada. Texto inicial do primeiro bloco.' },
          { blockId: 'b2', page: 1, text: 'Continuacao do primeiro capitulo.' },
          { blockId: 'b3', page: 2, text: 'Capitulo 2: O Conflito. Acontece algo inesperado.' },
          { blockId: 'b4', page: 3, text: 'Capitulo 3: O Desfecho. Fechamento da narrativa.' },
        ],
      },
    });
    expect(previewRes.status()).toBe(201);
    const preview = (await previewRes.json()) as {
      id: string;
      workspaceId: string;
      proposedTitle: string;
      blocks: Array<{ blockId: string }>;
      chapters: Array<{ title: string; startBlockIndex: number; endBlockIndex: number }>;
      version: number;
      status: string;
    };
    expect(preview.status).toBe('DRAFT');
    expect(preview.version).toBe(1);
    expect(preview.blocks).toHaveLength(4);
    expect(preview.chapters.length).toBeGreaterThanOrEqual(1);

    // UC-283: Preview must NOT create a work yet
    const worksDuringRes = await page.request.get('/api/works');
    expect(worksDuringRes.status()).toBe(200);
    const worksDuring = (await worksDuringRes.json()) as { items?: Array<{ id: string }> };
    expect((worksDuring.items ?? []).length).toBe(countBefore);

    // UC-283: Cross-tenant preview read returns 404
    const ctxB = await browser.newContext();
    const pageB = await ctxB.newPage();
    const sessionB = await registerSyntheticAccountB(pageB);
    const headersB = { 'X-CSRF-Token': sessionB.csrfToken };

    const wsBRes = await pageB.request.post('/api/workspaces/personal', {
      headers: headersB,
      data: { name: `E2E Import B ${suffix}` },
    });
    expect(wsBRes.status()).toBe(201);
    const wsB = (await wsBRes.json()) as { id: string };
    expect(
      (
        await pageB.request.put('/api/session/workspace', {
          headers: headersB,
          data: { workspaceId: wsB.id },
        })
      ).status(),
    ).toBe(200);

    const crossGetRes = await pageB.request.get(`/api/imports/previews/${preview.id}`);
    expect(crossGetRes.status()).toBe(404);

    // UC-284: Overlapping / gapped chapter boundaries -> 400
    const overlapRes = await page.request.patch(`/api/imports/previews/${preview.id}/chapters`, {
      headers: headersA,
      data: {
        expectedVersion: 1,
        chapters: [
          { title: 'Cap 1', startBlockIndex: 0, endBlockIndex: 2 },
          { title: 'Cap 2', startBlockIndex: 1, endBlockIndex: 3 },
        ],
      },
    });
    expect(overlapRes.status()).toBe(400);

    // UC-284: Stale expectedVersion -> 409
    const staleRes = await page.request.patch(`/api/imports/previews/${preview.id}/chapters`, {
      headers: headersA,
      data: {
        expectedVersion: 99,
        chapters: [
          { title: 'Cap 1', startBlockIndex: 0, endBlockIndex: 1 },
          { title: 'Cap 2', startBlockIndex: 2, endBlockIndex: 2 },
          { title: 'Cap 3', startBlockIndex: 3, endBlockIndex: 3 },
        ],
      },
    });
    expect(staleRes.status()).toBe(409);

    // UC-284: Valid 3-chapter split & rename -> 200
    const patchRes = await page.request.patch(`/api/imports/previews/${preview.id}/chapters`, {
      headers: headersA,
      data: {
        proposedTitle: `Manuscrito Revisado ${suffix}`,
        expectedVersion: 1,
        chapters: [
          { title: 'Capitulo I - Abertura', startBlockIndex: 0, endBlockIndex: 1 },
          { title: 'Capitulo II - Virada', startBlockIndex: 2, endBlockIndex: 2 },
          { title: 'Capitulo III - Epilogo', startBlockIndex: 3, endBlockIndex: 3 },
        ],
      },
    });
    expect(patchRes.status()).toBe(200);
    const patched = (await patchRes.json()) as {
      version: number;
      proposedTitle: string;
      chapters: Array<{ title: string; startBlockIndex: number; endBlockIndex: number }>;
    };
    expect(patched.version).toBe(2);
    expect(patched.chapters).toHaveLength(3);

    // UC-285: Cross-tenant commit blocked -> 404
    const crossCommitRes = await pageB.request.post(`/api/imports/previews/${preview.id}/commit`, {
      headers: headersB,
      data: { idempotencyKey: `cross-${suffix}` },
    });
    expect(crossCommitRes.status()).toBe(404);
    await ctxB.close();

    // UC-285: Atomic commit creates work + manuscript + 3 ordered chapters and chapter revisions.
    const idemKey = `commit-${suffix}`;
    const commitRes = await page.request.post(`/api/imports/previews/${preview.id}/commit`, {
      headers: headersA,
      data: {
        title: `Obra Confirmada ${suffix}`,
        idempotencyKey: idemKey,
      },
    });
    expect(commitRes.status()).toBe(201);
    const committed = (await commitRes.json()) as {
      workId: string;
      manuscriptId: string;
      chapterIds: string[];
      chapterCount: number;
      deduplicated: boolean;
    };
    expect(committed.workId).toBeTruthy();
    expect(committed.manuscriptId).toBeTruthy();
    expect(committed.chapterCount).toBe(3);
    expect(committed.chapterIds).toHaveLength(3);
    expect(committed.deduplicated).toBe(false);
    const importedOutlineRes = await page.request.get(`/api/manuscripts/${committed.manuscriptId}/outline`);
    expect(importedOutlineRes.status()).toBe(200);
    const importedOutline = (await importedOutlineRes.json()) as {
      parts: Array<{ children: Array<{ sectionType: string; children: Array<{ sectionType: string }> }> }>;
      chapters: Array<{ sectionType: string; children: Array<{ sectionType: string }> }>;
    };
    const importedChapters = [...importedOutline.parts.flatMap((part) => part.children), ...importedOutline.chapters];
    expect(importedChapters).toHaveLength(3);
    expect(importedChapters.every((chapter) => chapter.sectionType === 'CHAPTER' && chapter.children.length === 0)).toBe(true);

    // UC-285: Idempotent retry with same idempotencyKey returns deduplicated: true & same workId
    const retryRes = await page.request.post(`/api/imports/previews/${preview.id}/commit`, {
      headers: headersA,
      data: {
        title: `Obra Confirmada ${suffix}`,
        idempotencyKey: idemKey,
      },
    });
    expect([200, 201]).toContain(retryRes.status());
    const retried = (await retryRes.json()) as {
      workId: string;
      deduplicated: boolean;
    };
    expect(retried.deduplicated).toBe(true);
    expect(retried.workId).toBe(committed.workId);

    const worksAfterRes = await page.request.get('/api/works');
    expect(worksAfterRes.status()).toBe(200);
    const worksAfter = (await worksAfterRes.json()) as { items?: Array<{ id: string }> } | Array<{ id: string }>;
    const countAfter = Array.isArray(worksAfter) ? worksAfter.length : (worksAfter.items ?? []).length;
    expect(countAfter).toBe(countBefore + 1);
  });

  test('runs local OCR for scanned and mixed PDFs without duplicating textual pages or calling external APIs (UC-286)', async ({
    page,
  }) => {
    const suffix = uniqueSuffix();
    const sessionA = await loginAccountA(page);
    const headersA = { 'X-CSRF-Token': sessionA.csrfToken };

    const wsARes = await page.request.post('/api/workspaces/personal', {
      headers: headersA,
      data: { name: `E2E OCR A ${suffix}` },
    });
    expect(wsARes.status()).toBe(201);
    const wsA = (await wsARes.json()) as { id: string };
    expect(
      (
        await page.request.put('/api/session/workspace', {
          headers: headersA,
          data: { workspaceId: wsA.id },
        })
      ).status(),
    ).toBe(200);

    const samplePdfBase64 = Buffer.from('%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF').toString('base64');

    const ocrRes = await page.request.post('/api/imports/ocr-pdf', {
      headers: headersA,
      data: {
        contentBase64: samplePdfBase64,
        languages: ['por', 'eng'],
        mockOcrPages: [
          { page: 1, text: 'Pagina 1 ja possui texto nativo extraido.', quality: 0.95 },
          { page: 2, text: 'Pagina 2 digitalizada com baixa nitidez.', quality: 0.55 },
        ],
      },
    });
    expect(ocrRes.status()).toBe(200);
    const ocr = (await ocrRes.json()) as {
      blocks: Array<{ blockId: string; page: number; text: string }>;
      lowQualityWarning: boolean;
      externalCalls: number;
      languages: string[];
    };
    expect(ocr.externalCalls).toBe(0);
    expect(ocr.lowQualityWarning).toBe(true);
    expect(ocr.languages).toEqual(['por', 'eng']);
    // Mixed PDF: page 1 & page 2 each appear once (no duplicate textual pages)
    const page1Blocks = ocr.blocks.filter((b) => b.page === 1);
    const page2Blocks = ocr.blocks.filter((b) => b.page === 2);
    expect(page1Blocks).toHaveLength(1);
    expect(page2Blocks).toHaveLength(1);
  });
});
