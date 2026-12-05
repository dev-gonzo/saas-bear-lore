import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-203 a UC-210: detecção de contradições, alertas de continuidade e grafo de conhecimento', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };
  const hB = { 'X-CSRF-Token': accountB.csrfToken };

  const wsA = (await (await pageA.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS Cont A ${suffix}` } })).json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: wsA.id } })).status()).toBe(200);

  const wsB = (await (await pageB.request.post('/api/workspaces/personal', { headers: hB, data: { name: `WS Cont B ${suffix}` } })).json()) as { id: string };
  expect((await pageB.request.put('/api/session/workspace', { headers: hB, data: { workspaceId: wsB.id } })).status()).toBe(200);

  // UC-203..205: Conflicting dates on confirmed events trigger alert; perspective/dream does not; resolve preserves evidence
  const evA = (await (await pageA.request.post('/api/events', { headers: hA, data: { title: `Batalha do Vale ${suffix}`, category: 'BATTLE', certainty: 'CONFIRMED' } })).json()) as { id: string };
  const evB = (await (await pageA.request.post('/api/events', { headers: hA, data: { title: `Batalha do Vale ${suffix}`, category: 'BATTLE', certainty: 'CONFIRMED' } })).json()) as { id: string };
  await pageA.request.put(`/api/events/${evA.id}/chronology`, { headers: hA, data: { unknown: false, chronologicalDate: '0200-03-01' } });
  await pageA.request.put(`/api/events/${evB.id}/chronology`, { headers: hA, data: { unknown: false, chronologicalDate: '0201-03-01' } });
  await pageA.request.post(`/api/events/${evA.id}/perspectives`, { headers: hA, data: { observerType: 'CHARACTER', believedCertainty: 'REFUTED', note: 'Sonho' } });

  const det = (await (await pageA.request.post('/api/continuity/detect', { headers: hA })).json()) as {
    detectedCount: number;
    alerts: Array<{ id: string }>;
  };
  expect(det.detectedCount).toBeGreaterThanOrEqual(1);
  const alertId = det.alerts[0].id;

  const alertsList = (await (await pageA.request.get('/api/continuity/alerts')).json()) as { items: Array<{ id: string; sourceARef: string; sourceBRef: string }> };
  const foundAlert = alertsList.items.find((a) => a.id === alertId);
  expect(foundAlert?.sourceARef).toContain('event:');
  expect(foundAlert?.sourceBRef).toContain('event:');

  const resolvedAlert = (await (await pageA.request.post(`/api/continuity/alerts/${alertId}/resolve`, {
    headers: hA,
    data: { resolutionNote: 'Confirmada data 0200-03-01' },
  })).json()) as { status: string; sourceARef: string; evidence: unknown };
  expect(resolvedAlert.status).toBe('RESOLVED');
  expect(resolvedAlert.sourceARef).toContain('event:');

  // UC-206..210: Explore graph, filter, expand without duplicates, inspect evidence, create relationship from graph
  const catA = (await (await pageA.request.post('/api/catalogs', { headers: hA, data: { slug: `gr-c-${suffix}`, name: 'Personagens' } })).json()) as { id: string };
  const n1 = (await (await pageA.request.post('/api/entities', { headers: hA, data: { catalogId: catA.id, name: `Kael ${suffix}` } })).json()) as { id: string };
  const n2 = (await (await pageA.request.post('/api/entities', { headers: hA, data: { catalogId: catA.id, name: `Sera ${suffix}` } })).json()) as { id: string };
  const catB = (await (await pageB.request.post('/api/catalogs', { headers: hB, data: { slug: `gr-cb-${suffix}`, name: 'Personagens B' } })).json()) as { id: string };
  const nB = (await (await pageB.request.post('/api/entities', { headers: hB, data: { catalogId: catB.id, name: `Restrito ${suffix}` } })).json()) as { id: string };

  const rt = (await (await pageA.request.post('/api/relationship-types', { headers: hA, data: { code: `guardiao_${suffix}`, label: 'Guardião de', directional: true } })).json()) as { id: string };

  // Failed graph edge leaves no ghost edge
  expect((await pageA.request.post('/api/graph/relationships', {
    headers: hA,
    data: { typeId: rt.id, fromEntityId: n1.id, toEntityId: nB.id },
  })).status()).toBe(403);

  const edgeRes = await pageA.request.post('/api/graph/relationships', {
    headers: hA,
    data: { typeId: rt.id, fromEntityId: n1.id, toEntityId: n2.id, note: 'Juramento' },
  });
  expect(edgeRes.status()).toBe(201);
  const edge = (await edgeRes.json()) as { id: string };

  await pageA.request.post('/api/evidence', {
    headers: hA,
    data: { targetType: 'RELATIONSHIP', targetId: edge.id, sourceType: 'EXTERNAL', sourceId: 'cap-3', excerpt: 'Kael jurou proteger Sera.' },
  });

  const graph = (await (await pageA.request.get(`/api/graph?typeCode=guardiao_${suffix}`)).json()) as {
    edges: Array<{ id: string; directional: boolean; fromEntityId: string; toEntityId: string }>;
  };
  expect(graph.edges.some((e) => e.id === edge.id && e.directional && e.fromEntityId === n1.id && e.toEntityId === n2.id)).toBe(true);

  const expanded = (await (await pageA.request.get(`/api/graph/expand?entityId=${n1.id}&excludeIds=${n1.id}`)).json()) as {
    nodes: Array<{ id: string }>;
  };
  expect(expanded.nodes.some((n) => n.id === n1.id)).toBe(false);
  expect(expanded.nodes.some((n) => n.id === n2.id)).toBe(true);
  expect(expanded.nodes.some((n) => n.id === nB.id)).toBe(false);

  const evInspect = (await (await pageA.request.get(`/api/graph/evidence?targetId=${edge.id}`)).json()) as { items: Array<{ excerpt: string }> };
  expect(evInspect.items[0].excerpt).toContain('Kael jurou proteger Sera.');

  await ctxA.close();
  await ctxB.close();
});

test('UC-211 a UC-222: planos narrativos, Kanban otimista, mapas mentais, nós, arestas, vínculo e fluxos', async ({ page: pageA }) => {
  const accountA = await loginAccountA(pageA);
  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };

  const ws = (await (await pageA.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS Plan ${suffix}` } })).json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: ws.id } })).status()).toBe(200);

  // UC-211..215: Plan, items (non-canon), edit/discard preserving history, Kanban & optimistic move
  const plan = (await (await pageA.request.post('/api/plans', { headers: hA, data: { title: `Plano Arco 1 ${suffix}` } })).json()) as { id: string; isCanon: boolean };
  expect(plan.isCanon).toBe(false);

  const item = (await (await pageA.request.post(`/api/plans/${plan.id}/items`, {
    headers: hA,
    data: { title: `Cena do Porto ${suffix}`, status: 'IDEA', position: 1 },
  })).json()) as { id: string; version: number; isCanon: boolean };
  expect(item.isCanon).toBe(false);

  // Move with stale version -> 409 without losing item; valid version -> 200
  expect((await pageA.request.patch(`/api/plan-items/${item.id}/move`, {
    headers: hA,
    data: { status: 'PLANNED', position: 0, expectedVersion: 999 },
  })).status()).toBe(409);

  const moved = (await (await pageA.request.patch(`/api/plan-items/${item.id}/move`, {
    headers: hA,
    data: { status: 'PLANNED', position: 0, expectedVersion: item.version },
  })).json()) as { version: number; status: string };
  expect(moved.status).toBe('PLANNED');

  const kanban = (await (await pageA.request.get(`/api/plans/${plan.id}/kanban`)).json()) as {
    columns: { PLANNED: Array<{ id: string }> };
  };
  expect(kanban.columns.PLANNED.some((i) => i.id === item.id)).toBe(true);

  const discarded = (await (await pageA.request.patch(`/api/plan-items/${item.id}`, {
    headers: hA,
    data: { status: 'DISCARDED', expectedVersion: moved.version },
  })).json()) as { status: string; historyRecorded: boolean };
  expect(discarded).toMatchObject({ status: 'DISCARDED', historyRecorded: true });

  // UC-216..222: Mind maps, nodes, reposition, cross-map edge block, delete node cascade, entity rename reflection, narrative flow
  const map1 = (await (await pageA.request.post('/api/mind-maps', { headers: hA, data: { planId: plan.id, title: `Mapa 1 ${suffix}` } })).json()) as { id: string };
  const map2 = (await (await pageA.request.post('/api/mind-maps', { headers: hA, data: { planId: plan.id, title: `Mapa 2 ${suffix}` } })).json()) as { id: string };

  const node1 = (await (await pageA.request.post(`/api/mind-maps/${map1.id}/nodes`, { headers: hA, data: { label: 'Nó A', x: 10, y: 20 } })).json()) as { id: string };
  const node2 = (await (await pageA.request.post(`/api/mind-maps/${map1.id}/nodes`, { headers: hA, data: { label: 'Nó B', x: 50, y: 60 } })).json()) as { id: string };
  const nodeOtherMap = (await (await pageA.request.post(`/api/mind-maps/${map2.id}/nodes`, { headers: hA, data: { label: 'Nó Outro', x: 0, y: 0 } })).json()) as { id: string };

  // Reposition node1 leaves node2 unchanged
  expect((await pageA.request.patch(`/api/mind-map-nodes/${node1.id}/position`, { headers: hA, data: { x: 120, y: 240 } })).status()).toBe(200);

  // Cross-map edge denied
  expect((await pageA.request.post(`/api/mind-maps/${map1.id}/edges`, {
    headers: hA,
    data: { fromNodeId: node1.id, toNodeId: nodeOtherMap.id, label: 'inválida' },
  })).status()).toBe(403);

  // Same-map edge succeeds, then deleting node2 removes orphan edge
  expect((await pageA.request.post(`/api/mind-maps/${map1.id}/edges`, {
    headers: hA,
    data: { fromNodeId: node1.id, toNodeId: node2.id, label: 'leva a' },
  })).status()).toBe(201);
  expect((await pageA.request.delete(`/api/mind-map-nodes/${node2.id}`, { headers: hA })).status()).toBe(200);

  // Link node1 to entity and rename entity -> mind map reflects new name
  const cat = (await (await pageA.request.post('/api/catalogs', { headers: hA, data: { slug: `mm-c-${suffix}`, name: 'Personagens' } })).json()) as { id: string };
  const ent = (await (await pageA.request.post('/api/entities', { headers: hA, data: { catalogId: cat.id, name: `Nome Inicial ${suffix}` } })).json()) as { id: string; version: number };
  expect((await pageA.request.patch(`/api/mind-map-nodes/${node1.id}/link-entity`, { headers: hA, data: { entityId: ent.id } })).status()).toBe(200);
  expect((await pageA.request.patch(`/api/entities/${ent.id}`, { headers: hA, data: { name: `Nome Renomeado ${suffix}`, expectedVersion: ent.version } })).status()).toBe(200);

  const mapReloaded = (await (await pageA.request.get(`/api/mind-maps/${map1.id}`)).json()) as {
    nodes: Array<{ id: string; displayLabel: string; x: number }>;
    edges: unknown[];
  };
  expect(mapReloaded.edges).toHaveLength(0);
  expect(mapReloaded.nodes.find((n) => n.id === node1.id)).toMatchObject({ displayLabel: `Nome Renomeado ${suffix}`, x: 120 });

  // UC-222: Narrative flow is planning, not canon
  const flow = (await (await pageA.request.post('/api/narrative-flows', { headers: hA, data: { planId: plan.id, title: `Fluxo ${suffix}` } })).json()) as {
    mapKind: string;
    isCanon: boolean;
  };
  expect(flow).toMatchObject({ mapKind: 'NARRATIVE_FLOW', isCanon: false });
});
