import { test, expect } from '@playwright/test';
import { loginAccountA, uniqueSuffix } from '../../fixtures/auth';

test('UC-183 a UC-185: conversa literária com evidências, ocultação de fonte revogada e exclusão', async ({ page }) => {
  const accountA = await loginAccountA(page);
  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };

  const ws = (await (await page.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS Conv ${suffix}` } })).json()) as { id: string };
  expect((await page.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: ws.id } })).status()).toBe(200);

  const src = (await (await page.request.post('/api/sources', { headers: hA, data: { title: `Fonte Chat ${suffix}` } })).json()) as { id: string };
  expect((await page.request.post('/api/indexing/chunk', {
    headers: hA,
    data: { sourceKind: 'SOURCE_EXTRACT', sourceId: src.id, text: `AmuletoRubi ${suffix} guarda o selo antigo.` },
  })).status()).toBe(201);

  const conv = (await (await page.request.post('/api/ai/conversations', { headers: hA, data: { title: `Dúvidas ${suffix}` } })).json()) as { id: string };

  // UC-183: Query with source returns citation; query without source indicates absence
  const msgWithSrc = await page.request.post(`/api/ai/conversations/${conv.id}/messages`, {
    headers: hA,
    data: { content: `AmuletoRubi ${suffix}` },
  });
  expect(msgWithSrc.status()).toBe(201);
  expect(((await msgWithSrc.json()) as { hasSource: boolean; citations: unknown[] }).hasSource).toBe(true);

  const msgNoSrc = await page.request.post(`/api/ai/conversations/${conv.id}/messages`, {
    headers: hA,
    data: { content: `TermoInexistenteXYZ_${suffix}` },
  });
  expect(msgNoSrc.status()).toBe(201);
  expect(((await msgNoSrc.json()) as { hasSource: boolean }).hasSource).toBe(false);

  // UC-184: Revoking/invalidating source stops history from re-exposing it
  expect((await page.request.post('/api/indexing/invalidate', {
    headers: hA,
    data: { sourceKind: 'SOURCE_EXTRACT', sourceId: src.id },
  })).status()).toBe(200);
  const hist = (await (await page.request.get(`/api/ai/conversations/${conv.id}/messages`)).json()) as {
    items: Array<{ hasSource: boolean; citations: unknown[] }>;
  };
  expect(hist.items.every((m) => m.hasSource === false && m.citations.length === 0)).toBe(true);

  // UC-185: Deleting conversation removes it from active listing
  expect((await page.request.delete(`/api/ai/conversations/${conv.id}`, { headers: hA })).status()).toBe(200);
  const convList = (await (await page.request.get('/api/ai/conversations')).json()) as { items: Array<{ id: string }> };
  expect(convList.items.some((c) => c.id === conv.id)).toBe(false);
});

test('UC-186 a UC-202: pipeline de extração narrativa, resolução, curadoria e marcação stale', async ({ page }) => {
  const accountA = await loginAccountA(page);
  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };

  const ws = (await (await page.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS Ext ${suffix}` } })).json()) as { id: string };
  expect((await page.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: ws.id } })).status()).toBe(200);

  const work = (await (await page.request.post('/api/works', { headers: hA, data: { title: `Obra Ext ${suffix}` } })).json()) as { id: string };
  const ms = (await (await page.request.post(`/api/works/${work.id}/manuscript`, { headers: hA })).json()) as { id: string };
  const ch = (await (await page.request.post(`/api/manuscripts/${ms.id}/chapters`, { headers: hA, data: { title: 'Cap 1' } })).json()) as { id: string };
  const sc = (await (await page.request.post(`/api/chapters/${ch.id}/scenes`, { headers: hA, data: { title: 'Cena Abismo' } })).json()) as { id: string };

  const cat = (await (await page.request.post('/api/catalogs', { headers: hA, data: { slug: `ext-c-${suffix}`, name: 'Personagens' } })).json()) as { id: string };
  const edu = (await (await page.request.post('/api/entities', { headers: hA, data: { catalogId: cat.id, name: 'Eduardo' } })).json()) as { id: string };
  const gonzo = (await (await page.request.post('/api/entities', { headers: hA, data: { catalogId: cat.id, name: 'Gonzo' } })).json()) as { id: string };
  await page.request.post(`/api/entities/${edu.id}/aliases`, { headers: hA, data: { alias: 'Edu' } });
  await page.request.post(`/api/entities/${gonzo.id}/aliases`, { headers: hA, data: { alias: 'Gonzo' } });

  const sceneText =
    'Ontem Edu caiu no abismo com a Espada. Depois Gonzo teve um sonho onde chamavam de apelido e mencionaram idade.';

  // UC-186 & UC-202: Same extraction request is deduplicated
  const ext1 = await page.request.post(`/api/extractions/scenes/${sc.id}`, {
    headers: hA,
    data: { revisionNumber: 1, text: sceneText, eventCategory: 'UNKNOWN_CATEGORY_XYZ' },
  });
  expect(ext1.status()).toBe(201);
  const job1 = (await ext1.json()) as { id: string; deduplicated: boolean };
  expect(job1.deduplicated).toBe(false);

  const ext2 = await page.request.post(`/api/extractions/scenes/${sc.id}`, {
    headers: hA,
    data: { revisionNumber: 1, text: sceneText, eventCategory: 'UNKNOWN_CATEGORY_XYZ' },
  });
  expect(ext2.status()).toBe(201);
  expect(((await ext2.json()) as { deduplicated: boolean; skippedUnchanged: boolean })).toMatchObject({
    deduplicated: true,
    skippedUnchanged: true,
  });

  // UC-187..199: Inspect extracted proposals
  const jobData = (await (await page.request.get(`/api/extractions/jobs/${job1.id}`)).json()) as {
    proposals: Array<{ proposalKind: string; certainty: string; payload: Record<string, unknown> }>;
  };
  const kinds = jobData.proposals.map((p) => p.proposalKind);
  expect(kinds).toEqual(
    expect.arrayContaining(['ENTITY_CANDIDATE', 'ALIAS', 'ATTRIBUTE', 'EVENT', 'INFERENCE', 'STATE_CHANGE', 'TEMPORAL', 'PERSPECTIVE', 'CAUSALITY']),
  );
  // UC-191: No kinship inferred without explicit marker
  expect(kinds).not.toContain('RELATIONSHIP');
  // UC-198: Absent character does not receive knowledge without evidence
  expect(kinds).not.toContain('KNOWLEDGE');

  const evProp = jobData.proposals.find((p) => p.proposalKind === 'EVENT');
  expect(evProp?.payload.unknownCategory).toBe(true); // UC-193
  const stateProp = jobData.proposals.find((p) => p.proposalKind === 'STATE_CHANGE');
  expect(stateProp?.certainty).toBe('POSSIBLE'); // UC-197
  expect(stateProp?.payload.confirmedDead).toBe(false);
  const tempProp = jobData.proposals.find((p) => p.proposalKind === 'TEMPORAL');
  expect(tempProp?.payload.chronologicalDate).toBeNull(); // UC-195
  const perspProp = jobData.proposals.find((p) => p.proposalKind === 'PERSPECTIVE');
  expect(perspProp?.payload.realOccurrence).toBe(false); // UC-196
  const causProp = jobData.proposals.find((p) => p.proposalKind === 'CAUSALITY');
  expect(causProp?.payload.confirmedCause).toBe(false); // UC-199

  // UC-188: Resolve candidates (Edu & Gonzo)
  const resolved = (await (await page.request.post(`/api/extractions/jobs/${job1.id}/resolve-candidates`, { headers: hA, data: {} })).json()) as {
    resolutions: Array<{ surfaceText: string; resolvedEntityId?: string }>;
  };
  expect(resolved.resolutions.find((r) => r.surfaceText === 'Edu')?.resolvedEntityId).toBe(edu.id);
  expect(resolved.resolutions.find((r) => r.surfaceText === 'Gonzo')?.resolvedEntityId).toBe(gonzo.id);

  // UC-200: Forward to curation (none becomes canon before approval)
  const fwd = (await (await page.request.post(`/api/extractions/jobs/${job1.id}/forward-curation`, { headers: hA })).json()) as {
    forwardedCount: number;
    curationItemIds: string[];
  };
  expect(fwd.forwardedCount).toBeGreaterThan(0);

  // UC-201: Mark scene proposals stale -> blocks approval without staleReviewed: true
  expect((await page.request.post(`/api/extractions/scenes/${sc.id}/mark-stale`, { headers: hA })).status()).toBe(200);
  const firstItemId = fwd.curationItemIds[0];
  expect((await page.request.post(`/api/curation/${firstItemId}/approve`, { headers: hA, data: {} })).status()).toBe(409);
  expect((await page.request.post(`/api/curation/${firstItemId}/approve`, { headers: hA, data: { staleReviewed: true } })).status()).toBe(200);
});
