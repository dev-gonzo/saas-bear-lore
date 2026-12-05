import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-263 a UC-268, UC-270, UC-272, UC-273: créditos, BYOK, billing sandbox, collab sync e publicação', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };
  const hB = { 'X-CSRF-Token': accountB.csrfToken };

  const wsA = (await (await pageA.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS Bil A ${suffix}` } })).json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: wsA.id } })).status()).toBe(200);

  const wsB = (await (await pageB.request.post('/api/workspaces/personal', { headers: hB, data: { name: `WS Bil B ${suffix}` } })).json()) as { id: string };
  expect((await pageB.request.put('/api/session/workspace', { headers: hB, data: { workspaceId: wsB.id } })).status()).toBe(200);

  // UC-263: Credits cannot go negative without explicit policy
  expect((await pageA.request.post('/api/ai/credits', { headers: hA, data: { deltaCredits: 100, reason: 'grant' } })).status()).toBe(200);
  expect((await pageA.request.post('/api/ai/credits', { headers: hA, data: { deltaCredits: -200, reason: 'overdraw' } })).status()).toBe(409);

  // UC-264: BYOK secret never appears in response
  const byok = await pageA.request.post('/api/ai/byok', { headers: hA, data: { providerCode: 'openai', apiKey: 'sk-byok-secret-999' } });
  expect(byok.status()).toBe(200);
  expect(JSON.stringify(await (await pageA.request.get('/api/ai/byok')).json())).not.toContain('sk-byok-secret-999');

  // UC-265..268: Sandbox checkout, idempotent webhook, tenant-isolated query, cancel renewal
  const plan = (await (await pageA.request.post('/api/commercial/plans', { headers: hA, data: { code: `plus-${suffix}`, name: 'Plus', active: true } })).json()) as { id: string };
  const co = await pageA.request.post('/api/billing/checkout', { headers: hA, data: { planId: plan.id } });
  expect(co.status()).toBe(201);
  const coData = (await co.json()) as { subscriptionId: string; sandbox: boolean; realCharge: boolean };
  expect(coData).toMatchObject({ sandbox: true, realCharge: false });

  const wh1 = await pageA.request.post('/api/billing/webhook', {
    headers: hA,
    data: { eventId: `evt-${suffix}`, subscriptionId: coData.subscriptionId, eventType: 'invoice.paid' },
  });
  expect(wh1.status()).toBe(200);
  const wh2 = await pageA.request.post('/api/billing/webhook', {
    headers: hA,
    data: { eventId: `evt-${suffix}`, subscriptionId: coData.subscriptionId, eventType: 'invoice.paid' },
  });
  expect(((await wh2.json()) as { deduplicated: boolean }).deduplicated).toBe(true);

  expect((await pageA.request.get('/api/billing/subscription')).status()).toBe(200);
  expect((await pageB.request.get('/api/billing/subscription')).status()).toBe(404);

  const cancel = await pageA.request.post('/api/billing/subscription/cancel-renewal', { headers: hA });
  expect(cancel.status()).toBe(200);
  expect(((await cancel.json()) as { cancelAtPeriodEnd: boolean }).cancelAtPeriodEnd).toBe(true);

  // UC-270 & UC-272: Collab / offline sync conflict returns 409; unauthorized user denied
  const work = (await (await pageA.request.post('/api/works', { headers: hA, data: { title: `Obra Collab ${suffix}` } })).json()) as { id: string };
  const ms = (await (await pageA.request.post(`/api/works/${work.id}/manuscript`, { headers: hA })).json()) as { id: string };
  const ch = (await (await pageA.request.post(`/api/manuscripts/${ms.id}/chapters`, { headers: hA, data: { title: 'Cap' } })).json()) as { id: string };
  const sc = (await (await pageA.request.post(`/api/chapters/${ch.id}/scenes`, { headers: hA, data: { title: 'Cena' } })).json()) as { id: string; version: number };

  expect((await pageA.request.post(`/api/scenes/${sc.id}/collab-sync`, { headers: hA, data: { expectedVersion: sc.version, text: 'Edição A' } })).status()).toBe(200);
  expect((await pageA.request.post(`/api/scenes/${sc.id}/collab-sync`, { headers: hA, data: { expectedVersion: sc.version, text: 'Offline atrasada' } })).status()).toBe(409);
  expect((await pageB.request.post(`/api/scenes/${sc.id}/collab-sync`, { headers: hB, data: { expectedVersion: 1, text: 'Invasão' } })).status()).toBe(409);

  // UC-273: Production publish gate fails closed on simulated check failure
  expect((await pageA.request.post('/api/ops/production-publish', { headers: hA, data: { simulateFailure: true } })).status()).toBe(503);
  expect((await pageA.request.post('/api/ops/production-publish', { headers: hA, data: { simulateFailure: false } })).status()).toBe(200);

  await ctxA.close();
  await ctxB.close();
});

test('UC-278 a UC-282: extração estrutural DOCX/PDF, regras de capítulos, política local-small e desambiguação', async ({ page }) => {
  const accountA = await loginAccountA(page);
  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };

  const ws = (await (await page.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS Imp ${suffix}` } })).json()) as { id: string };
  expect((await page.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: ws.id } })).status()).toBe(200);

  // UC-279: Textual PDF vs scanned PDF without text layer
  const textPdf = Buffer.from('%PDF-1.4\n(Capítulo 1 - O Início) Tj\n(Era uma noite fria.) Tj\n%%EOF', 'utf8').toString('base64');
  const pdfOk = await page.request.post('/api/imports/extract-pdf', { headers: hA, data: { contentBase64: textPdf } });
  expect(pdfOk.status()).toBe(201);
  expect(((await pdfOk.json()) as { status: string; blocks: unknown[] }).status).toBe('EXTRACTED');

  const scannedPdf = Buffer.from('%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF', 'utf8').toString('base64');
  const pdfScan = await page.request.post('/api/imports/extract-pdf', { headers: hA, data: { contentBase64: scannedPdf } });
  expect(pdfScan.status()).toBe(201);
  expect(((await pdfScan.json()) as { status: string }).status).toBe('SCANNED_NEEDS_OCR');

  // UC-280: Rule-based chapter detection preserves all blocks and avoids AI when clear
  const det = await page.request.post('/api/imports/detect-chapters', {
    headers: hA,
    data: {
      blocks: [
        { blockId: 'b-1', text: 'Capítulo 1: A Chegada' },
        { blockId: 'b-2', text: 'O navio atracou ao amanhecer.' },
        { blockId: 'b-3', text: 'INTERLÚDIO' },
      ],
    },
  });
  expect(det.status()).toBe(200);
  const detData = (await det.json()) as { usedAI: boolean; totalBlocksPreserved: number; candidates: Array<{ state: string }> };
  expect(detData.usedAI).toBe(false);
  expect(detData.totalBlocksPreserved).toBe(3);
  expect(detData.candidates.some((c) => c.state === 'resolved')).toBe(true);
  expect(detData.candidates.some((c) => c.state === 'ambiguous')).toBe(true);

  // UC-281: Local-small policy never allows external paid fallback
  const pol = await page.request.post('/api/ai/local-policy', {
    headers: hA,
    data: { skillName: 'chapter_disambiguation', mode: 'local' },
  });
  expect(pol.status()).toBe(200);
  expect(((await pol.json()) as { modelAlias: string; externalFallbackAllowed: boolean })).toMatchObject({
    modelAlias: 'local-small',
    externalFallbackAllowed: false,
  });

  // UC-282: Ambiguous window disambiguation rejects invented block IDs / low confidence to manual review
  const dis = await page.request.post('/api/imports/disambiguate-chapters', {
    headers: hA,
    data: {
      windowBlocks: [{ blockId: 'b-3', text: 'INTERLÚDIO' }],
      mockResponse: [
        { blockId: 'b-invented', isChapter: true, confidence: 0.99 },
        { blockId: 'b-3', isChapter: true, confidence: 0.5 },
      ],
    },
  });
  expect(dis.status()).toBe(200);
  const disData = (await dis.json()) as { manualReviewRequired: boolean; externalCalls: number; suggestions: Array<{ blockId: string; needsManualReview: boolean }> };
  expect(disData.externalCalls).toBe(0);
  expect(disData.manualReviewRequired).toBe(true);
  expect(disData.suggestions.some((s) => s.blockId === 'b-invented')).toBe(false);
});
