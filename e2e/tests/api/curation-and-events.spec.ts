import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-123 a UC-135: relações, evidências, curadoria, mesclagem/undo e regras de resolução', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };
  const hB = { 'X-CSRF-Token': accountB.csrfToken };

  const wsA = (await (await pageA.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS A ${suffix}` } })).json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: wsA.id } })).status()).toBe(200);

  const wsB = (await (await pageB.request.post('/api/workspaces/personal', { headers: hB, data: { name: `WS B ${suffix}` } })).json()) as { id: string };
  expect((await pageB.request.put('/api/session/workspace', { headers: hB, data: { workspaceId: wsB.id } })).status()).toBe(200);

  // Setup Works, Catalog, Field, and Entities
  const workA1 = (await (await pageA.request.post('/api/works', { headers: hA, data: { title: `Obra 1 ${suffix}` } })).json()) as { id: string };
  const workA2 = (await (await pageA.request.post('/api/works', { headers: hA, data: { title: `Obra 2 ${suffix}` } })).json()) as { id: string };

  const catA = (await (await pageA.request.post('/api/catalogs', { headers: hA, data: { slug: `chars-${suffix}`, name: 'Personagens' } })).json()) as { id: string };
  expect((await pageA.request.post(`/api/catalogs/${catA.id}/fields`, { headers: hA, data: { fieldKey: 'origin', label: 'Origem', fieldType: 'TEXT', required: false } })).status()).toBe(201);
  const ent1 = (await (await pageA.request.post('/api/entities', { headers: hA, data: { catalogId: catA.id, name: `Arion ${suffix}`, summary: 'Herói' } })).json()) as { id: string };
  const ent2 = (await (await pageA.request.post('/api/entities', { headers: hA, data: { catalogId: catA.id, name: `Bram ${suffix}`, summary: 'Mentor' } })).json()) as { id: string };

  const catB = (await (await pageB.request.post('/api/catalogs', { headers: hB, data: { slug: `chars-b-${suffix}`, name: 'Personagens B' } })).json()) as { id: string };
  const entB = (await (await pageB.request.post('/api/entities', { headers: hB, data: { catalogId: catB.id, name: `Outro ${suffix}`, summary: 'Tenant B' } })).json()) as { id: string };

  // UC-123 & UC-124 & UC-125 & UC-126: Relationship types, directional creation, cross-tenant block, list, revoke
  const relTypeRes = await pageA.request.post('/api/relationship-types', {
    headers: hA,
    data: { code: `mentor_of_${suffix}`, label: 'Mentor de', directional: true },
  });
  expect(relTypeRes.status()).toBe(201);
  const relType = (await relTypeRes.json()) as { id: string; directional: boolean };
  expect(relType.directional).toBe(true);

  const relRes = await pageA.request.post('/api/relationships', {
    headers: hA,
    data: { typeId: relType.id, fromEntityId: ent2.id, toEntityId: ent1.id, note: 'Treinamento inicial' },
  });
  expect(relRes.status()).toBe(201);
  const rel = (await relRes.json()) as { id: string; fromEntityId: string; toEntityId: string };
  expect(rel.fromEntityId).toBe(ent2.id);
  expect(rel.toEntityId).toBe(ent1.id);

  // Cross-tenant relationship must fail
  const crossRel = await pageA.request.post('/api/relationships', {
    headers: hA,
    data: { typeId: relType.id, fromEntityId: ent1.id, toEntityId: entB.id },
  });
  expect(crossRel.status()).toBe(403);

  const listRel1 = (await (await pageA.request.get(`/api/relationships?entityId=${ent1.id}`)).json()) as { items: Array<{ id: string }> };
  expect(listRel1.items.some((r) => r.id === rel.id)).toBe(true);

  // UC-127: Evidence binding & cross-tenant rejection
  const evRes = await pageA.request.post('/api/evidence', {
    headers: hA,
    data: { targetType: 'RELATIONSHIP', targetId: rel.id, sourceType: 'EXTERNAL', sourceId: 'nota-autoral-1', excerpt: 'Trecho comprobatório' },
  });
  expect(evRes.status()).toBe(201);

  const crossEv = await pageB.request.post('/api/evidence', {
    headers: hB,
    data: { targetType: 'RELATIONSHIP', targetId: rel.id, sourceType: 'EXTERNAL', sourceId: 'x', excerpt: 'invasao' },
  });
  expect(crossEv.status()).toBe(403);

  // UC-126: Revoke relationship
  const delRel = await pageA.request.delete(`/api/relationships/${rel.id}`, { headers: hA });
  expect(delRel.status()).toBe(200);
  const listRel2 = (await (await pageA.request.get(`/api/relationships?entityId=${ent1.id}`)).json()) as { items: Array<{ id: string }> };
  expect(listRel2.items.some((r) => r.id === rel.id)).toBe(false);

  // UC-128..131: Curation queue, conflict confirmation, idempotent approve, edit preserving original, reject
  const cur1 = (await (await pageA.request.post('/api/curation/items', {
    headers: hA,
    data: { itemType: 'FACT', payload: { field: 'origin', value: 'Norte' }, hasConflict: true },
  })).json()) as { id: string };
  expect((await pageA.request.post(`/api/curation/${cur1.id}/approve`, { headers: hA, data: {} })).status()).toBe(409);
  const app1 = await pageA.request.post(`/api/curation/${cur1.id}/approve`, { headers: hA, data: { resolutionConfirmed: true } });
  expect(app1.status()).toBe(200);
  const app1Again = await pageA.request.post(`/api/curation/${cur1.id}/approve`, { headers: hA, data: { resolutionConfirmed: true } });
  expect(app1Again.status()).toBe(200);
  expect(((await app1Again.json()) as { idempotent?: boolean }).idempotent).toBe(true);

  const cur2 = (await (await pageA.request.post('/api/curation/items', {
    headers: hA,
    data: { itemType: 'FACT', payload: { field: 'origin', value: 'Sul' }, hasConflict: false },
  })).json()) as { id: string };
  const edited = (await (await pageA.request.patch(`/api/curation/${cur2.id}`, {
    headers: hA,
    data: { proposedPayload: { field: 'origin', value: 'Oeste' } },
  })).json()) as { originalPayload: { value: string }; proposedPayload: { value: string } };
  expect(edited.originalPayload.value).toBe('Sul');
  expect(edited.proposedPayload.value).toBe('Oeste');
  expect((await pageA.request.post(`/api/curation/${cur2.id}/reject`, { headers: hA })).status()).toBe(200);

  // UC-132..134: Merge preview (no mutation), merge, undo
  await pageA.request.post(`/api/entities/${ent1.id}/facts`, { headers: hA, data: { fieldKey: 'origin', value: 'Norte', certainty: 'CONFIRMED' } });
  await pageA.request.post(`/api/entities/${ent2.id}/facts`, { headers: hA, data: { fieldKey: 'origin', value: 'Sul', certainty: 'CONFIRMED' } });
  expect((await pageA.request.post(`/api/entities/${ent1.id}/aliases`, { headers: hA, data: { alias: `O Jovem ${suffix}` } })).status()).toBe(201);

  const previewRes = await pageA.request.post('/api/entities/merge-preview', {
    headers: hA,
    data: { sourceEntityId: ent1.id, targetEntityId: ent2.id },
  });
  expect(previewRes.status()).toBe(200);
  const preview = (await previewRes.json()) as { aliasCount: number; conflicts: Array<{ fieldKey: string }> };
  // The preview includes the explicit alias and the source canonical name that merge preserves.
  expect(preview.aliasCount).toBe(2);
  expect(preview.conflicts.length).toBe(1);

  const mergeRes = await pageA.request.post('/api/entities/merge', {
    headers: hA,
    data: { sourceEntityId: ent1.id, targetEntityId: ent2.id },
  });
  expect(mergeRes.status()).toBe(201);
  const mergeData = (await mergeRes.json()) as { id: string; movedAliasIds: string[] };
  expect(mergeData.movedAliasIds.length).toBe(1);

  const entitiesAfterMerge = (await (await pageA.request.get(`/api/entities?catalogId=${catA.id}`)).json()) as { items: Array<{ id: string }> };
  expect(entitiesAfterMerge.items.some((e) => e.id === ent1.id)).toBe(false);

  const undoRes = await pageA.request.post(`/api/entity-merges/${mergeData.id}/undo`, { headers: hA });
  expect(undoRes.status()).toBe(200);
  const entitiesAfterUndo = (await (await pageA.request.get(`/api/entities?catalogId=${catA.id}`)).json()) as { items: Array<{ id: string }> };
  expect(entitiesAfterUndo.items.some((e) => e.id === ent1.id)).toBe(true);

  // UC-135: Scoped authorial resolution rules
  expect((await pageA.request.post('/api/resolution-rules', {
    headers: hA,
    data: { scopeType: 'WORK', scopeId: workA1.id, aliasText: 'Corvo', entityId: ent1.id },
  })).status()).toBe(201);
  expect((await pageA.request.post('/api/resolution-rules', {
    headers: hA,
    data: { scopeType: 'WORK', scopeId: workA2.id, aliasText: 'Corvo', entityId: ent2.id },
  })).status()).toBe(201);

  const rulesW1 = (await (await pageA.request.get(`/api/resolution-rules?scopeType=WORK&scopeId=${workA1.id}&aliasText=Corvo`)).json()) as { items: Array<{ entityId: string }> };
  const rulesW2 = (await (await pageA.request.get(`/api/resolution-rules?scopeType=WORK&scopeId=${workA2.id}&aliasText=Corvo`)).json()) as { items: Array<{ entityId: string }> };
  expect(rulesW1.items[0].entityId).toBe(ent1.id);
  expect(rulesW2.items[0].entityId).toBe(ent2.id);

  await ctxA.close();
  await ctxB.close();
});

test('UC-136 a UC-142: eventos narrativos, certeza, inferências, cronologia e perspectivas', async ({ page }) => {
  const accountA = await loginAccountA(page);
  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };

  const ws = (await (await page.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS Ev ${suffix}` } })).json()) as { id: string };
  expect((await page.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: ws.id } })).status()).toBe(200);

  // UC-136: Explicit event
  const evRes = await page.request.post('/api/events', {
    headers: hA,
    data: { title: `Queda no Abismo ${suffix}`, category: 'FALL', certainty: 'CONFIRMED' },
  });
  expect(evRes.status()).toBe(201);
  const ev = (await evRes.json()) as { id: string; certainty: string };
  expect(ev.certainty).toBe('CONFIRMED');

  // UC-138: Inferred consequence (POSSIBLE death)
  const infRes = await page.request.post(`/api/events/${ev.id}/inferences`, {
    headers: hA,
    data: { title: `Possível morte ${suffix}`, category: 'DEATH', certainty: 'POSSIBLE' },
  });
  expect(infRes.status()).toBe(201);
  const inf = (await infRes.json()) as { id: string; isInferred: boolean; certainty: string };
  expect(inf.isInferred).toBe(true);
  expect(inf.certainty).toBe('POSSIBLE');

  // UC-137: Approving POSSIBLE event keeps certainty = POSSIBLE
  const certRes = await page.request.patch(`/api/events/${inf.id}/certainty`, {
    headers: hA,
    data: { certainty: 'POSSIBLE', approvalStatus: 'APPROVED' },
  });
  expect(certRes.status()).toBe(200);
  const certData = (await certRes.json()) as { certainty: string; approvalStatus: string };
  expect(certData.certainty).toBe('POSSIBLE');
  expect(certData.approvalStatus).toBe('APPROVED');

  // UC-139: Search by category returns inferred event
  const searchRes = (await (await page.request.get('/api/events/search?category=DEATH')).json()) as { items: Array<{ id: string; isInferred: boolean }> };
  expect(searchRes.items.some((e) => e.id === inf.id && e.isInferred)).toBe(true);

  // UC-140 & UC-141: Unknown chronology & narrative position remain independent
  const chronRes = await page.request.put(`/api/events/${ev.id}/chronology`, {
    headers: hA,
    data: { unknown: true, chronologicalDate: null },
  });
  expect(chronRes.status()).toBe(200);
  const posRes = await page.request.put(`/api/events/${ev.id}/narrative-position`, {
    headers: hA,
    data: { narrativePosition: 3 },
  });
  expect(posRes.status()).toBe(200);
  const posData = (await posRes.json()) as { narrativePosition: number; chronologicalDate: string | null; chronologyUnknown: boolean };
  expect(posData.narrativePosition).toBe(3);
  expect(posData.chronologicalDate).toBeNull();
  expect(posData.chronologyUnknown).toBe(true);

  // UC-142: Observer perspective does not alter canonical certainty
  const perspRes = await page.request.post(`/api/events/${inf.id}/perspectives`, {
    headers: hA,
    data: { observerType: 'READER', believedCertainty: 'REFUTED', note: 'Leitor viu pista contrária' },
  });
  expect(perspRes.status()).toBe(201);
  const perspData = (await perspRes.json()) as { believedCertainty: string; canonicalCertainty: string };
  expect(perspData.believedCertainty).toBe('REFUTED');
  expect(perspData.canonicalCertainty).toBe('POSSIBLE');
});
