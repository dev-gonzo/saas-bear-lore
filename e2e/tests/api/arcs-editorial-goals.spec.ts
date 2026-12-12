import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-223 a UC-226 & UC-241/242: ramificações, arcos, vínculo planejado/escrito, metas e evolução', async ({ page }) => {
  const accountA = await registerSyntheticAccountB(page);
  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };

  const ws = (await (await page.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS Arc ${suffix}` } })).json()) as { id: string };
  expect((await page.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: ws.id } })).status()).toBe(200);

  const work = (await (await page.request.post('/api/works', { headers: hA, data: { title: `Obra Arc ${suffix}` } })).json()) as { id: string };
  const plan = (await (await page.request.post('/api/plans', { headers: hA, data: { workId: work.id, title: `Plano ${suffix}` } })).json()) as { id: string };
  const pItem = (await (await page.request.post(`/api/plans/${plan.id}/items`, { headers: hA, data: { title: 'Clímax no farol' } })).json()) as { id: string };

  // UC-223: Narrative flow branches coexist without confirming occurrence
  const flow = (await (await page.request.post('/api/narrative-flows', { headers: hA, data: { planId: plan.id, title: `Fluxo ${suffix}` } })).json()) as { id: string };
  const rootNode = (await (await page.request.post(`/api/mind-maps/${flow.id}/nodes`, { headers: hA, data: { label: 'Início', x: 0, y: 0 } })).json()) as { id: string };
  const branchRes = await page.request.post(`/api/narrative-flows/${flow.id}/branches`, {
    headers: hA,
    data: { fromNodeId: rootNode.id, options: ['Rota A: Traição', 'Rota B: Aliança'] },
  });
  expect(branchRes.status()).toBe(201);
  const branchData = (await branchRes.json()) as { branches: Array<{ confirmedOccurrence: boolean }>; isCanon: boolean };
  expect(branchData.isCanon).toBe(false);
  expect(branchData.branches).toHaveLength(2);
  expect(branchData.branches.every((b) => b.confirmedOccurrence === false)).toBe(true);

  // UC-224 & UC-225 & UC-226: Arc, stage (non-canon), link planned item to written event (distinguishable)
  const arc = (await (await page.request.post('/api/arcs', { headers: hA, data: { planId: plan.id, workId: work.id, title: `Arco Redenção ${suffix}` } })).json()) as { id: string };
  const stage = (await (await page.request.post(`/api/arcs/${arc.id}/stages`, { headers: hA, data: { plannedItemId: pItem.id, title: 'Queda', stageOrder: 1 } })).json()) as { isCanon: boolean };
  expect(stage.isCanon).toBe(false);

  const ev = (await (await page.request.post('/api/events', { headers: hA, data: { workId: work.id, title: 'Batalha do Farol', category: 'BATTLE', certainty: 'CONFIRMED' } })).json()) as { id: string };
  const linkRes = await page.request.post(`/api/plan-items/${pItem.id}/link-event`, {
    headers: hA,
    data: { eventId: ev.id, status: 'ALIGNED' },
  });
  expect(linkRes.status()).toBe(201);
  expect(((await linkRes.json()) as { plannedIsCanon: boolean; writtenIsCanon: boolean })).toMatchObject({ plannedIsCanon: false, writtenIsCanon: true });

  // UC-241 & UC-242: Writing goal rejects invalid target; evolution shows negative delta when text shrinks
  expect((await page.request.post('/api/writing-goals', { headers: hA, data: { workId: work.id, targetWords: 0 } })).status()).toBe(400);
  expect((await page.request.post('/api/writing-goals', { headers: hA, data: { workId: work.id, targetWords: 50000 } })).status()).toBe(201);

  const ms = (await (await page.request.post(`/api/works/${work.id}/manuscript`, { headers: hA })).json()) as { id: string };
  const ch = (await (await page.request.post(`/api/manuscripts/${ms.id}/chapters`, { headers: hA, data: { title: 'Cap 1' } })).json()) as { id: string };
  const sc = (await (await page.request.post(`/api/chapters/${ch.id}/scenes`, { headers: hA, data: { title: 'Cena 1' } })).json()) as { id: string; version: number };

  const put1 = await page.request.put(`/api/scenes/${sc.id}/content`, {
    headers: hA,
    data: { content: { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'um dois tres quatro cinco seis' }] }] }, expectedVersion: sc.version },
  });
  const v2 = ((await put1.json()) as { version: number }).version;
  await page.request.put(`/api/scenes/${sc.id}/content`, {
    headers: hA,
    data: { content: { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'um dois' }] }] }, expectedVersion: v2 },
  });

  const evo = (await (await page.request.get(`/api/works/${work.id}/writing-evolution`)).json()) as {
    currentWords: number;
    targetWords: number;
    points: Array<{ deltaWords: number }>;
  };
  expect(evo.targetWords).toBe(50000);
  expect(evo.points.some((p) => p.deltaWords < 0)).toBe(true);
});

test('UC-227 a UC-240: diretrizes, vocabulário, revisões editoriais, fila de sugestões, 409, edição e rejeição', async ({ page }) => {
  const accountA = await loginAccountA(page);
  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };

  const ws = (await (await page.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS Ed ${suffix}` } })).json()) as { id: string };
  expect((await page.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: ws.id } })).status()).toBe(200);

  const work1 = (await (await page.request.post('/api/works', { headers: hA, data: { title: `Obra Ed 1 ${suffix}` } })).json()) as { id: string };
  const work2 = (await (await page.request.post('/api/works', { headers: hA, data: { title: `Obra Ed 2 ${suffix}` } })).json()) as { id: string };

  // UC-227 & UC-228: Scoped guideline & vocabulary
  expect((await page.request.post('/api/editorial/guidelines', {
    headers: hA,
    data: { scopeType: 'WORK', scopeId: work1.id, title: 'Tom sombrio', ruleText: 'Evitar humor' },
  })).status()).toBe(201);
  expect((await page.request.post('/api/editorial/vocabulary', {
    headers: hA,
    data: { scopeType: 'WORK', scopeId: work1.id, term: `Kharadrim_${suffix}` },
  })).status()).toBe(201);

  const gWork2 = (await (await page.request.get(`/api/editorial/guidelines?scopeType=WORK&scopeId=${work2.id}`)).json()) as { items: unknown[] };
  expect(gWork2.items).toHaveLength(0);
  const vWork2 = (await (await page.request.get(`/api/editorial/vocabulary?scopeType=WORK&scopeId=${work2.id}`)).json()) as { items: unknown[] };
  expect(vWork2.items).toHaveLength(0);

  const ms = (await (await page.request.post(`/api/works/${work1.id}/manuscript`, { headers: hA })).json()) as { id: string };
  const ch = (await (await page.request.post(`/api/manuscripts/${ms.id}/chapters`, { headers: hA, data: { title: 'Cap Ed' } })).json()) as { id: string };
  const sc = (await (await page.request.post(`/api/chapters/${ch.id}/scenes`, { headers: hA, data: { title: 'Cena Ed' } })).json()) as { id: string; version: number };
  await page.request.put(`/api/scenes/${sc.id}/content`, {
    headers: hA,
    data: { content: { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'Texto original teh cena.' }] }] }, expectedVersion: sc.version },
  });

  // UC-229..236: Request grammar & pacing reviews without mutating original
  const revGram = await page.request.post('/api/editorial/reviews', {
    headers: hA,
    data: { sectionId: sc.id, reviewKind: 'GRAMMAR', excerpt: 'Texto original teh cena.' },
  });
  expect(revGram.status()).toBe(201);
  const sug1 = (await revGram.json()) as { suggestionId: string; originalModified: boolean; isInterpretation: boolean };
  expect(sug1.originalModified).toBe(false);
  expect(sug1.isInterpretation).toBe(false);

  const revPac = await page.request.post('/api/editorial/reviews', {
    headers: hA,
    data: { sectionId: sc.id, reviewKind: 'PACING', excerpt: 'Texto original teh cena.' },
  });
  expect(revPac.status()).toBe(201);
  const sug2 = (await revPac.json()) as { suggestionId: string; isInterpretation: boolean };
  expect(sug2.isInterpretation).toBe(true);

  // UC-239 & UC-238: Edit suggestion preserving original, conflict 409, accept creates new revision
  const edited = await page.request.patch(`/api/editorial/suggestions/${sug1.suggestionId}`, {
    headers: hA,
    data: { editedText: 'Texto revisado pelo autor.' },
  });
  expect(edited.status()).toBe(200);
  expect(((await edited.json()) as { originalProposedText: string; editedText: string })).toMatchObject({
    originalProposedText: 'Texto original the cena.',
    editedText: 'Texto revisado pelo autor.',
  });

  expect((await page.request.post(`/api/editorial/suggestions/${sug1.suggestionId}/accept`, {
    headers: hA,
    data: { expectedVersion: 999 },
  })).status()).toBe(409);

  const accepted = await page.request.post(`/api/editorial/suggestions/${sug1.suggestionId}/accept`, {
    headers: hA,
    data: {},
  });
  expect(accepted.status()).toBe(200);
  expect(((await accepted.json()) as { status: string; appliedRevisionNumber: number }).appliedRevisionNumber).toBeGreaterThanOrEqual(2);

  // UC-237 & UC-240: sug2 is now obsolete because section advanced; reject removes it from active queue
  const queueBeforeReject = (await (await page.request.get('/api/editorial/suggestions')).json()) as {
    items: Array<{ id: string; obsolete: boolean }>;
  };
  expect(queueBeforeReject.items.find((i) => i.id === sug2.suggestionId)?.obsolete).toBe(true);

  expect((await page.request.post(`/api/editorial/suggestions/${sug2.suggestionId}/reject`, { headers: hA })).status()).toBe(200);
  const queueAfterReject = (await (await page.request.get('/api/editorial/suggestions')).json()) as { items: Array<{ id: string }> };
  expect(queueAfterReject.items.some((i) => i.id === sug2.suggestionId)).toBe(false);
});
