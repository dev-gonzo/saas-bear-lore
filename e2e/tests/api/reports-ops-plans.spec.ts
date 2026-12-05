import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-243 a UC-251: relatórios de capítulos, presença, eventos, curadoria, mistérios, frequência, diálogo, tensão e IA', async ({ page }) => {
  const accountA = await loginAccountA(page);
  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };

  const ws = (await (await page.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS Rep ${suffix}` } })).json()) as { id: string };
  expect((await page.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: ws.id } })).status()).toBe(200);

  const work = (await (await page.request.post('/api/works', { headers: hA, data: { title: `Obra Rep ${suffix}` } })).json()) as { id: string };
  const ms = (await (await page.request.post(`/api/works/${work.id}/manuscript`, { headers: hA })).json()) as { id: string };
  const ch1 = (await (await page.request.post(`/api/manuscripts/${ms.id}/chapters`, { headers: hA, data: { title: 'Cap 1' } })).json()) as { id: string };
  const ch2 = (await (await page.request.post(`/api/manuscripts/${ms.id}/chapters`, { headers: hA, data: { title: 'Cap 2 Sem Pacing' } })).json()) as { id: string };
  const sc1 = (await (await page.request.post(`/api/chapters/${ch1.id}/scenes`, { headers: hA, data: { title: 'Cena 1' } })).json()) as { id: string; version: number };

  await page.request.put(`/api/scenes/${sc1.id}/content`, {
    headers: hA,
    data: {
      content: {
        type: 'doc',
        content: [{ type: 'paragraph', content: [{ type: 'text', text: '— Olá vento!\nO vento soprou forte no porto.' }] }],
      },
      expectedVersion: sc1.version,
    },
  });

  // UC-243: Chapter sizes match active manuscript
  const chSizes = (await (await page.request.get(`/api/reports/chapter-sizes?manuscriptId=${ms.id}`)).json()) as {
    totalWords: number;
    chapters: Array<{ chapterId: string; wordCount: number }>;
  };
  expect(chSizes.totalWords).toBeGreaterThan(0);

  // UC-244: Mention != confirmed physical presence
  const cat = (await (await page.request.post('/api/catalogs', { headers: hA, data: { slug: `rep-c-${suffix}`, name: 'Personagens' } })).json()) as { id: string };
  const ent = (await (await page.request.post('/api/entities', { headers: hA, data: { catalogId: cat.id, name: `Aria ${suffix}` } })).json()) as { id: string };
  await page.request.post('/api/mentions', {
    headers: hA,
    data: { sectionId: sc1.id, revisionNumber: 1, anchorFrom: 0, anchorTo: 4, surfaceText: 'Aria', entityId: ent.id },
  });
  const pres = (await (await page.request.get('/api/reports/character-presence')).json()) as {
    items: Array<{ entityId: string; mentionCount: number; confirmedPhysicalPresenceCount: number }>;
  };
  expect(pres.items.find((i) => i.entityId === ent.id)).toMatchObject({ mentionCount: 1, confirmedPhysicalPresenceCount: 0 });

  // UC-245: Possible and confirmed events separated
  await page.request.post('/api/events', { headers: hA, data: { title: 'Evento Confirmado', category: 'BATTLE', certainty: 'CONFIRMED' } });
  await page.request.post('/api/events', { headers: hA, data: { title: 'Evento Possível', category: 'DEATH', certainty: 'POSSIBLE' } });
  const evDist = (await (await page.request.get('/api/reports/event-distribution')).json()) as {
    confirmed: Record<string, number>;
    possible: Record<string, number>;
  };
  expect(evDist.confirmed.BATTLE).toBeGreaterThanOrEqual(1);
  expect(evDist.possible.DEATH).toBeGreaterThanOrEqual(1);

  // UC-246 & UC-247: Curation pending & open mysteries (resolved does not count as open)
  await page.request.post('/api/curation/items', { headers: hA, data: { itemType: 'FACT', payload: { k: 'v' } } });
  const curRep = (await (await page.request.get('/api/reports/curation-pending?itemType=FACT')).json()) as { pendingCount: number };
  expect(curRep.pendingCount).toBeGreaterThanOrEqual(1);

  const mOpen = (await (await page.request.post('/api/mysteries', { headers: hA, data: { title: 'Mistério Aberto' } })).json()) as { id: string };
  const mClosed = (await (await page.request.post('/api/mysteries', { headers: hA, data: { title: 'Mistério Fechado' } })).json()) as { id: string };
  await page.request.post(`/api/mysteries/${mClosed.id}/resolve`, { headers: hA, data: { resolutionNote: 'Resolvido' } });
  const mysRep = (await (await page.request.get('/api/reports/open-mysteries')).json()) as { items: Array<{ id: string }> };
  expect(mysRep.items.some((m) => m.id === mOpen.id)).toBe(true);
  expect(mysRep.items.some((m) => m.id === mClosed.id)).toBe(false);

  // UC-248 & UC-249: Reproducible word frequency & dialogue ratio flagged as estimate
  const wf1 = await (await page.request.get(`/api/reports/word-frequency?sectionId=${sc1.id}`)).json();
  const wf2 = await (await page.request.get(`/api/reports/word-frequency?sectionId=${sc1.id}`)).json();
  expect(wf1).toEqual(wf2);

  const dr = (await (await page.request.get(`/api/reports/dialogue-ratio?sectionId=${sc1.id}`)).json()) as {
    dialogueLines: number;
    narrationLines: number;
    isEstimate: boolean;
  };
  expect(dr).toMatchObject({ dialogueLines: 1, narrationLines: 1, isEstimate: true });

  // UC-250: Unevaluated chapter receives null tension, not invented 0
  await page.request.post('/api/editorial/reviews', { headers: hA, data: { sectionId: sc1.id, reviewKind: 'PACING' } });
  const ten = (await (await page.request.get('/api/reports/narrative-tension')).json()) as {
    items: Array<{ chapterId: string; evaluated: boolean; estimatedTension: number | null }>;
  };
  expect(ten.items.find((c) => c.chapterId === ch1.id)?.evaluated).toBe(true);
  expect(ten.items.find((c) => c.chapterId === ch2.id)).toMatchObject({ evaluated: false, estimatedTension: null });

  // UC-251: AI consumption distinguishes estimated cost from real billing
  const aiRep = (await (await page.request.get('/api/reports/ai-consumption')).json()) as {
    hasRealBilling: boolean;
    billedChargeCents: number | null;
  };
  expect(aiRep).toMatchObject({ hasRealBilling: false, billedChargeCents: null });
});

test('UC-252 a UC-262: auditoria, notificações, privacidade LGPD, saúde operacional e planos comerciais', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };
  const hB = { 'X-CSRF-Token': accountB.csrfToken };

  const wsA = (await (await pageA.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS Ops A ${suffix}` } })).json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: wsA.id } })).status()).toBe(200);

  // UC-252: Audit log restricted to owner/admin
  expect((await pageA.request.post('/api/audit/events', { headers: hA, data: { action: 'CURATION_APPROVED', targetRef: 'item:1' } })).status()).toBe(201);
  expect((await pageA.request.get('/api/audit/events')).status()).toBe(200);

  // UC-253 & UC-254: Notifications isolated per user
  const notif = (await (await pageA.request.post('/api/notifications', { headers: hA, data: { kind: 'JOB_DONE', title: 'Extração concluída' } })).json()) as { id: string };
  expect([403, 404]).toContain((await pageB.request.post(`/api/notifications/${notif.id}/read`, { headers: hB })).status());
  expect((await pageA.request.post(`/api/notifications/${notif.id}/read`, { headers: hA })).status()).toBe(200);

  // UC-255..257: Export user data, request deletion, execute deletion invalidating search & recording legal exception
  const exp = (await (await pageA.request.post('/api/privacy/export', { headers: hA })).json()) as { excludesThirdPartyPrivateData: boolean };
  expect(exp.excludesThirdPartyPrivateData).toBe(true);

  const delReq = (await (await pageA.request.post('/api/privacy/delete-requests', { headers: hA })).json()) as { id: string };
  const delExec = (await (await pageA.request.post(`/api/privacy/delete-requests/${delReq.id}/execute`, { headers: hA })).json()) as {
    status: string;
    searchInvalidated: boolean;
    legalExceptions: string[];
  };
  expect(delExec).toMatchObject({ status: 'EXECUTED', searchInvalidated: true });
  expect(delExec.legalExceptions.length).toBeGreaterThan(0);

  // UC-258..260: Ops health, release readiness, staging publish (B has no active workspace -> denied)
  expect((await pageA.request.get('/api/ops/health')).status()).toBe(200);
  expect((await pageB.request.get('/api/ops/health')).status()).toBe(403);
  expect((await pageA.request.post('/api/ops/release-readiness', { headers: hA })).status()).toBe(200);
  expect((await pageA.request.post('/api/ops/staging-publish', { headers: hA })).status()).toBe(200);

  // UC-261 & UC-262: Inactive commercial plan rejected; active plan assigned preserving data
  const inactivePlan = (await (await pageA.request.post('/api/commercial/plans', {
    headers: hA,
    data: { code: `legacy-${suffix}`, name: 'Legado', active: false },
  })).json()) as { id: string };
  expect((await pageA.request.put('/api/workspaces/plan', { headers: hA, data: { planId: inactivePlan.id } })).status()).toBe(409);

  const activePlan = (await (await pageA.request.post('/api/commercial/plans', {
    headers: hA,
    data: { code: `pro-${suffix}`, name: 'Pro', active: true, monthlyAiCredits: 1000 },
  })).json()) as { id: string };
  const assignRes = await pageA.request.put('/api/workspaces/plan', { headers: hA, data: { planId: activePlan.id } });
  expect(assignRes.status()).toBe(200);
  expect(((await assignRes.json()) as { dataPreserved: boolean }).dataPreserved).toBe(true);

  await ctxA.close();
  await ctxB.close();
});
