import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-163 a UC-171: busca híbrida, embeddings versionados, ciclos, invalidação, reindexação e contexto', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };
  const hB = { 'X-CSRF-Token': accountB.csrfToken };

  const wsA = (await (await pageA.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS RAG A ${suffix}` } })).json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: wsA.id } })).status()).toBe(200);

  const wsB = (await (await pageB.request.post('/api/workspaces/personal', { headers: hB, data: { name: `WS RAG B ${suffix}` } })).json()) as { id: string };
  expect((await pageB.request.put('/api/session/workspace', { headers: hB, data: { workspaceId: wsB.id } })).status()).toBe(200);

  // Seed source & chunk in A and B
  const srcA = (await (await pageA.request.post('/api/sources', { headers: hA, data: { title: `Crônica A ${suffix}` } })).json()) as { id: string };
  const srcB = (await (await pageB.request.post('/api/sources', { headers: hB, data: { title: `Crônica B ${suffix}` } })).json()) as { id: string };

  const textA = `A espada de obsidiana ${suffix} foi forjada no vulcão norte.`;
  expect((await pageA.request.post('/api/indexing/chunk', {
    headers: hA,
    data: { sourceKind: 'SOURCE_EXTRACT', sourceId: srcA.id, text: textA, chunkSize: 200 },
  })).status()).toBe(201);
  expect((await pageB.request.post('/api/indexing/chunk', {
    headers: hB,
    data: { sourceKind: 'SOURCE_EXTRACT', sourceId: srcB.id, text: `Segredo exclusivo tenant B ${suffix}`, chunkSize: 200 },
  })).status()).toBe(201);

  const chunksA = (await (await pageA.request.get(`/api/indexing/chunks?sourceId=${srcA.id}`)).json()) as { items: Array<{ id: string }> };
  const chunkIdA = chunksA.items[0].id;

  // UC-163: Text search finds A, never leaks B
  const txtRes = (await (await pageA.request.get(`/api/search/text?q=${suffix}`)).json()) as { items: Array<{ sourceId: string }> };
  expect(txtRes.items.some((i) => i.sourceId === srcA.id)).toBe(true);
  expect(txtRes.items.some((i) => i.sourceId === srcB.id)).toBe(false);

  // UC-164: Incompatible dimension rejected (422); compatible succeeds and deduplicates
  expect((await pageA.request.post('/api/indexing/embeddings', {
    headers: hA,
    data: { chunkId: chunkIdA, modelName: 'bear-lore-embed-v1', dimensions: 1536 },
  })).status()).toBe(422);

  const emb1 = await pageA.request.post('/api/indexing/embeddings', {
    headers: hA,
    data: { chunkId: chunkIdA, modelName: 'bear-lore-embed-v1', dimensions: 8 },
  });
  expect(emb1.status()).toBe(201);
  const emb2 = await pageA.request.post('/api/indexing/embeddings', {
    headers: hA,
    data: { chunkId: chunkIdA, modelName: 'bear-lore-embed-v1', dimensions: 8 },
  });
  expect(emb2.status()).toBe(201);
  expect(((await emb2.json()) as { reused: boolean }).reused).toBe(true);

  // UC-165 & UC-168: Similarity & hybrid search deduplicate same chunk and never leak B
  const simRes = (await (await pageA.request.post('/api/search/similarity', {
    headers: hA,
    data: { query: textA, dimensions: 8, limit: 5 },
  })).json()) as { items: Array<{ sourceId: string }> };
  expect(simRes.items.some((i) => i.sourceId === srcA.id)).toBe(true);
  expect(simRes.items.some((i) => i.sourceId === srcB.id)).toBe(false);

  const hybRes = (await (await pageA.request.post('/api/search/hybrid', {
    headers: hA,
    data: { query: suffix, limit: 10 },
  })).json()) as { items: Array<{ chunkId: string }> };
  expect(hybRes.items.filter((i) => i.chunkId === chunkIdA)).toHaveLength(1);

  // UC-166: Structured search distinguishes POSSIBLE vs CONFIRMED death
  const catA = (await (await pageA.request.post('/api/catalogs', { headers: hA, data: { slug: `rag-c-${suffix}`, name: 'Personagens' } })).json()) as { id: string };
  const e1 = (await (await pageA.request.post('/api/entities', { headers: hA, data: { catalogId: catA.id, name: `Nó 1 ${suffix}` } })).json()) as { id: string };
  const e2 = (await (await pageA.request.post('/api/entities', { headers: hA, data: { catalogId: catA.id, name: `Nó 2 ${suffix}` } })).json()) as { id: string };
  await pageA.request.post(`/api/characters/${e1.id}/states`, {
    headers: hA,
    data: { stateKey: 'VITAL_STATUS', stateValue: 'DEAD', certainty: 'POSSIBLE', narrativePosition: 3 },
  });
  const structConfirmed = (await (await pageA.request.get('/api/search/structured?stateKey=VITAL_STATUS&stateValue=DEAD&certainty=CONFIRMED')).json()) as { items: Array<{ entityId: string }> };
  expect(structConfirmed.items.some((s) => s.entityId === e1.id)).toBe(false);

  // UC-167: Relation cycle does not loop infinitely
  const rt = (await (await pageA.request.post('/api/relationship-types', { headers: hA, data: { code: `aliado_${suffix}`, label: 'Aliado', directional: false } })).json()) as { id: string };
  await pageA.request.post('/api/relationships', { headers: hA, data: { typeId: rt.id, fromEntityId: e1.id, toEntityId: e2.id } });
  await pageA.request.post('/api/relationships', { headers: hA, data: { typeId: rt.id, fromEntityId: e2.id, toEntityId: e1.id } });
  const relSearch = await pageA.request.get(`/api/search/relations?entityId=${e1.id}&maxDepth=4`);
  expect(relSearch.status()).toBe(200);
  expect(((await relSearch.json()) as { visitedIds: string[] }).visitedIds).toEqual(expect.arrayContaining([e1.id, e2.id]));

  // UC-170 & UC-169: Reindex unchanged skips embedding; invalidate removes from search while preserving canon
  const reidxSkip = await pageA.request.post('/api/indexing/reindex', {
    headers: hA,
    data: { sourceKind: 'SOURCE_EXTRACT', sourceId: srcA.id, text: textA },
  });
  expect(reidxSkip.status()).toBe(200);
  expect(((await reidxSkip.json()) as { skippedUnchanged: boolean; embeddingCalls: number })).toMatchObject({ skippedUnchanged: true, embeddingCalls: 0 });

  const invRes = await pageA.request.post('/api/indexing/invalidate', {
    headers: hA,
    data: { sourceKind: 'SOURCE_EXTRACT', sourceId: srcA.id },
  });
  expect(invRes.status()).toBe(200);
  const txtAfterInv = (await (await pageA.request.get(`/api/search/text?q=${suffix}`)).json()) as { items: unknown[] };
  expect(txtAfterInv.items).toHaveLength(0);

  // UC-171: Context builder excludes future knowledge and unauthorized work
  const workB = (await (await pageB.request.post('/api/works', { headers: hB, data: { title: `Obra B ${suffix}` } })).json()) as { id: string };
  await pageA.request.post(`/api/characters/${e1.id}/knowledge`, {
    headers: hA,
    data: { topic: 'Futuro', factSummary: 'Revelado depois', learnedAtPosition: 20 },
  });
  expect((await pageA.request.post('/api/context/build', { headers: hA, data: { query: 'segredo', workId: workB.id } })).status()).toBe(403);
  const ctxOk = (await (await pageA.request.post('/api/context/build', {
    headers: hA,
    data: { query: 'segredo', atNarrativePosition: 5 },
  })).json()) as { knowledge: unknown[] };
  expect(ctxOk.knowledge).toHaveLength(0);

  await ctxA.close();
  await ctxB.close();
});

test('UC-172 a UC-182: governança de IA, orçamento atômico, jobs, intenção, plano e conversa privada', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };
  const hB = { 'X-CSRF-Token': accountB.csrfToken };

  const wsA = (await (await pageA.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS AI A ${suffix}` } })).json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: wsA.id } })).status()).toBe(200);

  const wsB = (await (await pageB.request.post('/api/workspaces/personal', { headers: hB, data: { name: `WS AI B ${suffix}` } })).json()) as { id: string };
  expect((await pageB.request.put('/api/session/workspace', { headers: hB, data: { workspaceId: wsB.id } })).status()).toBe(200);

  // UC-172: Provider secret never returned; disabled provider not used
  const provRes = await pageA.request.post('/api/ai/providers', {
    headers: hA,
    data: { providerCode: 'openai', enabled: false, apiKey: 'sk-synthetic-secret-123', allowedModels: ['gpt-4o-mini'] },
  });
  expect(provRes.status()).toBe(200);
  const provText = JSON.stringify(await (await pageA.request.get('/api/ai/providers')).json());
  expect(provText).not.toContain('sk-synthetic-secret-123');

  // UC-173 & UC-177: Unauthorized model rejected; fallback never sends to disabled provider
  expect((await pageA.request.post('/api/ai/skills/model-selection', {
    headers: hA,
    data: { skillName: 'extract', providerCode: 'openai', modelName: 'gpt-4o-mini' },
  })).status()).toBe(403);

  const fbRes = await pageA.request.post('/api/ai/execute-fallback', {
    headers: hA,
    data: { candidates: ['openai', 'mock'], promptText: 'Analisar cena sintética' },
  });
  expect(fbRes.status()).toBe(200);
  expect(((await fbRes.json()) as { executedProvider: string; blockedProviders: string[] })).toMatchObject({
    executedProvider: 'mock',
    blockedProviders: ['openai'],
  });

  // UC-174 & UC-175 & UC-176: Prompt version, concurrent atomic budget cap, idempotent usage
  expect((await pageA.request.post('/api/ai/prompts', {
    headers: hA,
    data: { skillName: 'extract', versionTag: `v1-${suffix}`, templateText: 'Prompt sintético' },
  })).status()).toBe(201);

  expect((await pageA.request.post('/api/ai/budget/config', { headers: hA, data: { limitCents: 100 } })).status()).toBe(200);
  const [r1, r2] = await Promise.all([
    pageA.request.post('/api/ai/budget/reserve', { headers: hA, data: { amountCents: 70 } }),
    pageA.request.post('/api/ai/budget/reserve', { headers: hA, data: { amountCents: 70 } }),
  ]);
  expect([r1.status(), r2.status()].sort()).toEqual([200, 409]);

  const u1 = await pageA.request.post('/api/ai/usage/record', {
    headers: hA,
    data: { idempotencyKey: `idem-${suffix}`, providerCode: 'mock', modelName: 'bear-lore-mock', promptVersion: `v1-${suffix}`, tokensIn: 10, tokensOut: 20 },
  });
  expect(u1.status()).toBe(201);
  expect(((await u1.json()) as { costUnknown: boolean })).toMatchObject({ costUnknown: true });
  const u2 = await pageA.request.post('/api/ai/usage/record', {
    headers: hA,
    data: { idempotencyKey: `idem-${suffix}`, providerCode: 'mock', modelName: 'bear-lore-mock', promptVersion: `v1-${suffix}`, tokensIn: 10, tokensOut: 20 },
  });
  expect(((await u2.json()) as { deduplicated: boolean })).toMatchObject({ deduplicated: true });

  // UC-178 & UC-179: Jobs & cancellation blocks late result
  const job = (await (await pageA.request.post('/api/ai/jobs', {
    headers: hA,
    data: { skillName: 'extract', promptVersion: `v1-${suffix}`, incurredCostCents: 5 },
  })).json()) as { id: string };
  expect((await pageA.request.post(`/api/ai/jobs/${job.id}/cancel`, { headers: hA })).status()).toBe(200);
  expect((await pageA.request.post(`/api/ai/jobs/${job.id}/complete`, { headers: hA, data: { result: { ok: true } } })).status()).toBe(409);

  // UC-180 & UC-181: Ambiguous intent asks clarification; invalid query plan rejected
  const intAmb = (await (await pageA.request.post('/api/ai/intent/interpret', { headers: hA, data: { query: 'quem?' } })).json()) as { needsClarification: boolean };
  expect(intAmb.needsClarification).toBe(true);
  expect((await pageA.request.post('/api/ai/query-plan', { headers: hA, data: { intent: 'LOOKUP', branches: ['INVALID_BRANCH'] } })).status()).toBe(400);

  // UC-182: Private conversation isolated from other users
  const conv = (await (await pageA.request.post('/api/ai/conversations', { headers: hA, data: { title: `Chat ${suffix}` } })).json()) as { id: string };
  expect((await pageA.request.get(`/api/ai/conversations/${conv.id}`)).status()).toBe(200);
  expect((await pageB.request.get(`/api/ai/conversations/${conv.id}`)).status()).toBe(404);

  await ctxA.close();
  await ctxB.close();
});
