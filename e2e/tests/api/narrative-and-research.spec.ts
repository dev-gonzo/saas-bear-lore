import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

test('UC-143 a UC-153: estados, conhecimento temporal, causalidade, refutação, mistérios e cronologia', async ({ page }) => {
  const accountA = await loginAccountA(page);
  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };

  const ws = (await (await page.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS Nar ${suffix}` } })).json()) as { id: string };
  expect((await page.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: ws.id } })).status()).toBe(200);

  const cat = (await (await page.request.post('/api/catalogs', { headers: hA, data: { slug: `chars-nar-${suffix}`, name: 'Personagens' } })).json()) as { id: string };
  const charA = (await (await page.request.post('/api/entities', { headers: hA, data: { catalogId: cat.id, name: `Lyra ${suffix}`, summary: 'Protagonista' } })).json()) as { id: string };

  // UC-143 & UC-152: Possible death does not produce confirmed dead; later state does not contaminate earlier query
  const st1 = await page.request.post(`/api/characters/${charA.id}/states`, {
    headers: hA,
    data: { stateKey: 'VITAL_STATUS', stateValue: 'DEAD', certainty: 'POSSIBLE', narrativePosition: 2 },
  });
  expect(st1.status()).toBe(201);
  expect(((await st1.json()) as { confirmedDead: boolean }).confirmedDead).toBe(false);

  await page.request.post(`/api/characters/${charA.id}/states`, {
    headers: hA,
    data: { stateKey: 'VITAL_STATUS', stateValue: 'ALIVE', certainty: 'CONFIRMED', narrativePosition: 8 },
  });

  const confirmedAt2 = (await (await page.request.get(`/api/characters/${charA.id}/states?atNarrativePosition=2&confirmedOnly=true`)).json()) as { items: unknown[] };
  expect(confirmedAt2.items).toHaveLength(0);
  const statesAt5 = (await (await page.request.get(`/api/characters/${charA.id}/states?atNarrativePosition=5`)).json()) as { items: Array<{ stateValue: string }> };
  expect(statesAt5.items.map((s) => s.stateValue)).toEqual(['DEAD']);

  // UC-144 & UC-153: Knowledge at later point is absent when querying earlier position
  await page.request.post(`/api/characters/${charA.id}/knowledge`, {
    headers: hA,
    data: { topic: 'Segredo da Torre', factSummary: 'O rei sabia do pacto', learnedAtPosition: 10 },
  });
  const knowAt4 = (await (await page.request.get(`/api/characters/${charA.id}/knowledge?atNarrativePosition=4`)).json()) as { items: unknown[] };
  expect(knowAt4.items).toHaveLength(0);
  const knowAt10 = (await (await page.request.get(`/api/characters/${charA.id}/knowledge?atNarrativePosition=10`)).json()) as { items: Array<{ topic: string }> };
  expect(knowAt10.items).toHaveLength(1);

  // UC-145, UC-146 & UC-151: Causality (coincidence vs causal), refutation preserving history, flashback timeline
  const ev1 = (await (await page.request.post('/api/events', { headers: hA, data: { title: 'Flashback Infância', category: 'MEMORY', certainty: 'CONFIRMED' } })).json()) as { id: string };
  const ev2 = (await (await page.request.post('/api/events', { headers: hA, data: { title: 'Morte Presumida', category: 'DEATH', certainty: 'PROBABLE' } })).json()) as { id: string };
  await page.request.put(`/api/events/${ev1.id}/narrative-position`, { headers: hA, data: { narrativePosition: 10 } });
  await page.request.put(`/api/events/${ev1.id}/chronology`, { headers: hA, data: { unknown: false, chronologicalDate: '0100-01-01' } });
  await page.request.put(`/api/events/${ev2.id}/narrative-position`, { headers: hA, data: { narrativePosition: 2 } });
  await page.request.put(`/api/events/${ev2.id}/chronology`, { headers: hA, data: { unknown: false, chronologicalDate: '0120-05-01' } });

  const timeline = (await (await page.request.get('/api/timeline')).json()) as {
    chronologicalOrder: Array<{ id: string }>;
    narrativeOrder: Array<{ id: string }>;
  };
  expect(timeline.chronologicalOrder[0].id).toBe(ev1.id);
  expect(timeline.narrativeOrder[0].id).toBe(ev2.id);

  // Coincidence does not become causal automatically
  const causListBefore = (await (await page.request.get(`/api/events/causality?eventId=${ev1.id}`)).json()) as { items: unknown[] };
  expect(causListBefore.items).toHaveLength(0);
  expect((await page.request.post('/api/events/causality', {
    headers: hA,
    data: { causeEventId: ev1.id, effectEventId: ev2.id, relationType: 'COINCIDENCE' },
  })).status()).toBe(201);

  // Refute event with evidence without deleting history
  const refuteRes = await page.request.post(`/api/events/${ev2.id}/refute`, {
    headers: hA,
    data: { sourceType: 'EXTERNAL', sourceId: 'cap-12', excerpt: 'Lyra reaparece viva no porto' },
  });
  expect(refuteRes.status()).toBe(200);
  expect(((await refuteRes.json()) as { certainty: string; previousCertainty: string })).toMatchObject({ certainty: 'REFUTED', previousCertainty: 'PROBABLE' });

  // UC-147..150: Mystery, clue (remains OPEN), revelation (filtered by position), resolve (preserves clues)
  const mys = (await (await page.request.post('/api/mysteries', {
    headers: hA,
    data: { title: `Quem abriu o cofre ${suffix}`, question: 'Qual chave foi usada?' },
  })).json()) as { id: string; status: string };
  expect(mys.status).toBe('OPEN');

  const clueRes = await page.request.post(`/api/mysteries/${mys.id}/clues`, {
    headers: hA,
    data: { title: 'Marca de cinzas', description: 'Cinzas na fechadura', narrativePosition: 3 },
  });
  expect(clueRes.status()).toBe(201);
  expect(((await clueRes.json()) as { mysteryStatus: string }).mysteryStatus).toBe('OPEN');

  await page.request.post(`/api/mysteries/${mys.id}/revelations`, {
    headers: hA,
    data: { summary: 'O mordomo usou a chave reserva', narrativePosition: 9 },
  });
  const revAt5 = (await (await page.request.get(`/api/mysteries/${mys.id}/revelations?atNarrativePosition=5`)).json()) as { items: unknown[] };
  expect(revAt5.items).toHaveLength(0);
  const revAt9 = (await (await page.request.get(`/api/mysteries/${mys.id}/revelations?atNarrativePosition=9`)).json()) as { items: unknown[] };
  expect(revAt9.items).toHaveLength(1);

  const resMys = await page.request.post(`/api/mysteries/${mys.id}/resolve`, {
    headers: hA,
    data: { resolutionNote: 'Caso encerrado no capítulo 9' },
  });
  expect(resMys.status()).toBe(200);
  expect(((await resMys.json()) as { status: string; clueCount: number })).toMatchObject({ status: 'RESOLVED', clueCount: 1 });
});

test('UC-154 a UC-162: fontes, extração, notas, busca externa mock, captura web SSRF e chunking idempotente', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const hA = { 'X-CSRF-Token': accountA.csrfToken };
  const hB = { 'X-CSRF-Token': accountB.csrfToken };

  const wsA = (await (await pageA.request.post('/api/workspaces/personal', { headers: hA, data: { name: `WS Res A ${suffix}` } })).json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: hA, data: { workspaceId: wsA.id } })).status()).toBe(200);

  const wsB = (await (await pageB.request.post('/api/workspaces/personal', { headers: hB, data: { name: `WS Res B ${suffix}` } })).json()) as { id: string };
  expect((await pageB.request.put('/api/session/workspace', { headers: hB, data: { workspaceId: wsB.id } })).status()).toBe(200);

  // UC-154: Create and edit source preserving ID
  const srcRes = await pageA.request.post('/api/sources', {
    headers: hA,
    data: { title: `Tratado Naval ${suffix}`, author: 'Almirante Fictício', sourceType: 'BOOK' },
  });
  expect(srcRes.status()).toBe(201);
  const src = (await srcRes.json()) as { id: string };

  const patchedSrc = await pageA.request.patch(`/api/sources/${src.id}`, {
    headers: hA,
    data: { title: `Tratado Naval Revisto ${suffix}` },
  });
  expect(patchedSrc.status()).toBe(200);
  expect(((await patchedSrc.json()) as { id: string }).id).toBe(src.id);

  // UC-155: Cross-tenant artifact link must fail
  const artBRes = await pageB.request.post('/api/artifacts/uploads', {
    headers: hB,
    data: { filename: 'secret.txt', mimeType: 'text/plain', sizeBytes: 15 },
  });
  expect(artBRes.status()).toBe(201);
  const artB = (await artBRes.json()) as { id: string };
  const crossLink = await pageA.request.post(`/api/sources/${src.id}/artifacts`, {
    headers: hA,
    data: { artifactId: artB.id },
  });
  expect(crossLink.status()).toBe(403);

  // UC-156: Extract text from synthetic PDF; reject invalid file
  const fakePdf = Buffer.from('%PDF-1.4\n1 0 obj\n<<>>\nstream\nBT (Navegacao historica sintetica) Tj ET\nendstream\nendobj\n%%EOF', 'utf8').toString('base64');
  const extOk = await pageA.request.post(`/api/sources/${src.id}/extract-text`, {
    headers: hA,
    data: { mimeType: 'application/pdf', contentBase64: fakePdf },
  });
  expect(extOk.status()).toBe(201);
  expect(((await extOk.json()) as { extractedText: string }).extractedText).toContain('Navegacao historica sintetica');

  const extBad = await pageA.request.post(`/api/sources/${src.id}/extract-text`, {
    headers: hA,
    data: { mimeType: 'application/pdf', contentBase64: Buffer.from('not-a-pdf', 'utf8').toString('base64') },
  });
  expect(extBad.status()).toBe(422);

  // UC-157, UC-158 & UC-161: Note, scene link, authorized reference open, cross-tenant block
  const note = (await (await pageA.request.post('/api/research/notes', {
    headers: hA,
    data: { sourceId: src.id, noteType: 'FACT', title: 'Velas latinas', body: 'Usadas no século XV', referenceLabel: 'p. 42' },
  })).json()) as { id: string; noteType: string };
  expect(note.noteType).toBe('FACT');

  const work = (await (await pageA.request.post('/api/works', { headers: hA, data: { title: `Obra Res ${suffix}` } })).json()) as { id: string };
  const ms = (await (await pageA.request.post(`/api/works/${work.id}/manuscript`, { headers: hA })).json()) as { id: string };
  const ch = (await (await pageA.request.post(`/api/manuscripts/${ms.id}/chapters`, { headers: hA, data: { title: 'Cap' } })).json()) as { id: string };
  const sc = (await (await pageA.request.post(`/api/chapters/${ch.id}/scenes`, { headers: hA, data: { title: 'Cena' } })).json()) as { id: string };

  expect((await pageA.request.post(`/api/scenes/${sc.id}/research-links`, {
    headers: hA,
    data: { noteId: note.id, sourceId: src.id },
  })).status()).toBe(201);

  expect((await pageA.request.get(`/api/research/references/${src.id}`)).status()).toBe(200);
  expect((await pageB.request.get(`/api/research/references/${src.id}`)).status()).toBe(404);

  // UC-159: External search mock works offline; live requires authorization & limit
  const mockSearch = await pageA.request.post('/api/research/external-search', {
    headers: hA,
    data: { query: 'astrolabio', mode: 'mock' },
  });
  expect(mockSearch.status()).toBe(200);
  expect(((await mockSearch.json()) as { provider: string }).provider).toBe('bear-lore-mock');
  expect((await pageA.request.post('/api/research/external-search', {
    headers: hA,
    data: { query: 'astrolabio', mode: 'live', liveAuthorized: false },
  })).status()).toBe(403);

  // UC-160: Web capture blocks internal/SSRF URLs, allows public URL preserving origin
  expect((await pageA.request.post('/api/research/web-capture', {
    headers: hA,
    data: { url: 'http://127.0.0.1:8080/admin' },
  })).status()).toBe(403);
  expect((await pageA.request.post('/api/research/web-capture', {
    headers: hA,
    data: { url: 'http://169.254.169.254/latest/meta-data/' },
  })).status()).toBe(403);
  const webCap = await pageA.request.post('/api/research/web-capture', {
    headers: hA,
    data: { url: 'https://example.org/astrolabio', title: 'Astrolábio', mockText: 'Texto capturado com origem.' },
  });
  expect(webCap.status()).toBe(201);
  expect(((await webCap.json()) as { url: string }).url).toBe('https://example.org/astrolabio');

  // UC-162: Idempotent chunking
  const textToChunk = 'Parágrafo de teste sintético para segmentação idempotente. '.repeat(6);
  const chunk1 = await pageA.request.post('/api/indexing/chunk', {
    headers: hA,
    data: { sourceKind: 'NOTE', sourceId: note.id, text: textToChunk, chunkSize: 100 },
  });
  expect(chunk1.status()).toBe(201);
  const c1Data = (await chunk1.json()) as { chunkCount: number; deduplicated: boolean };
  expect(c1Data.deduplicated).toBe(false);

  const chunk2 = await pageA.request.post('/api/indexing/chunk', {
    headers: hA,
    data: { sourceKind: 'NOTE', sourceId: note.id, text: textToChunk, chunkSize: 100 },
  });
  expect(chunk2.status()).toBe(201);
  const c2Data = (await chunk2.json()) as { chunkCount: number; deduplicated: boolean };
  expect(c2Data.deduplicated).toBe(true);
  expect(c2Data.chunkCount).toBe(c1Data.chunkCount);

  await ctxA.close();
  await ctxB.close();
});
