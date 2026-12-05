import { createHash } from 'node:crypto';
import { test, expect } from '@playwright/test';
import { loginAccountA, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';

const EICAR_TEST_STRING = 'X5O!P%@AP[4\\PZX54(P^)7CC)7}$EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*';

test('UC-059/060/061/062: upload privado, checksum, quarentena ClamAV (limpo e EICAR) e promoção segura', async ({ browser }) => {
  const ctxA = await browser.newContext();
  const pageA = await ctxA.newPage();
  const accountA = await loginAccountA(pageA);

  const ctxB = await browser.newContext();
  const pageB = await ctxB.newPage();
  const accountB = await registerSyntheticAccountB(pageB);

  const suffix = uniqueSuffix();
  const wsARes = await pageA.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { name: `E2E Artifacts A ${suffix}` },
  });
  expect(wsARes.status()).toBe(201);
  const wsA = (await wsARes.json()) as { id: string };
  expect((await pageA.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountA.csrfToken }, data: { workspaceId: wsA.id } })).status()).toBe(200);

  const wsBRes = await pageB.request.post('/api/workspaces/personal', {
    headers: { 'X-CSRF-Token': accountB.csrfToken },
    data: { name: `E2E Artifacts B ${suffix}` },
  });
  expect(wsBRes.status()).toBe(201);
  const wsB = (await wsBRes.json()) as { id: string };
  expect((await pageB.request.put('/api/session/workspace', { headers: { 'X-CSRF-Token': accountB.csrfToken }, data: { workspaceId: wsB.id } })).status()).toBe(200);

  // UC-059: rejeita prefixo/chave enviada pelo cliente e MIME inválido
  expect(
    (
      await pageA.request.post('/api/artifacts/uploads', {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { filename: 'nota.txt', mimeType: 'text/plain', sizeBytes: 10, quarantineKey: 'quarantine/alheio/nota.txt' },
      })
    ).status(),
  ).toBe(400);

  expect(
    (
      await pageA.request.post('/api/artifacts/uploads', {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { filename: 'script.sh', mimeType: 'application/x-sh', sizeBytes: 10 },
      })
    ).status(),
  ).toBe(400);

  // UC-059/060: reserva e upload benigno
  const cleanContent = Buffer.from(`Capítulo sintético ${suffix}\nTexto de regressão sem dados reais.`, 'utf8');
  const cleanSha = createHash('sha256').update(cleanContent).digest('hex');

  const initClean = await pageA.request.post('/api/artifacts/uploads', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { filename: 'capitulo-sintetico.txt', mimeType: 'text/plain', sizeBytes: cleanContent.length },
  });
  expect(initClean.status()).toBe(201);
  const cleanReservation = (await initClean.json()) as { id: string; quarantineKey: string; uploadUrl: string; status: string };
  expect(cleanReservation.quarantineKey).toMatch(new RegExp(`^quarantine/${wsA.id}/${cleanReservation.id}/`));
  expect(cleanReservation.status).toBe('UPLOAD_PENDING');

  const putClean = await pageA.request.put(cleanReservation.uploadUrl, {
    headers: { 'Content-Type': 'text/plain' },
    data: cleanContent,
  });
  expect(putClean.status()).toBe(204);

  // UC-060: checksum incorreto não disponibiliza nem conclui quarentena
  const badComplete = await pageA.request.post(`/api/artifacts/uploads/${cleanReservation.id}/complete`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { sha256: '0'.repeat(64) },
  });
  expect(badComplete.status()).toBe(400);

  const okComplete = await pageA.request.post(`/api/artifacts/uploads/${cleanReservation.id}/complete`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { sha256: cleanSha },
  });
  expect(okComplete.status()).toBe(200);
  const quarantined = (await okComplete.json()) as { status: string; downloadUrl?: string };
  expect(quarantined.status).toBe('QUARANTINED');
  expect(quarantined.downloadUrl).toBeUndefined();

  // Isolamento: conta B não acessa artefato de A
  expect((await pageB.request.get(`/api/artifacts/${cleanReservation.id}`)).status()).toBe(404);

  // UC-061 & UC-062: dispara job artifact.scan -> ClamAV aprova -> promove para AVAILABLE com URL curta
  const scanClean = await pageA.request.post(`/api/artifacts/${cleanReservation.id}/scan`, {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
  });
  expect(scanClean.status()).toBe(202);

  let promoted: { status: string; scanResult?: string; storageKey?: string; downloadUrl?: string } = { status: '' };
  await expect
    .poll(
      async () => {
        const res = await pageA.request.get(`/api/artifacts/${cleanReservation.id}`);
        if (!res.ok()) return '';
        promoted = (await res.json()) as typeof promoted;
        return promoted.status;
      },
      { timeout: 20000, intervals: [300, 600, 1000] },
    )
    .toBe('AVAILABLE');

  expect(promoted.scanResult).toBe('CLEAN');
  expect(promoted.storageKey).toMatch(new RegExp(`^artifacts/${wsA.id}/${cleanReservation.id}/`));
  expect(promoted.downloadUrl).toBeTruthy();

  const downloadRes = await pageA.request.get(promoted.downloadUrl!);
  expect(downloadRes.status()).toBe(200);
  expect(await downloadRes.text()).toBe(cleanContent.toString('utf8'));

  // UC-061 & UC-062: arquivo suspeito (assinatura de teste EICAR) é bloqueado e nunca recebe URL de leitura
  const eicarContent = Buffer.from(EICAR_TEST_STRING, 'utf8');
  const eicarSha = createHash('sha256').update(eicarContent).digest('hex');

  const initEicar = await pageA.request.post('/api/artifacts/uploads', {
    headers: { 'X-CSRF-Token': accountA.csrfToken },
    data: { filename: 'eicar-fixture.txt', mimeType: 'text/plain', sizeBytes: eicarContent.length },
  });
  expect(initEicar.status()).toBe(201);
  const eicarReservation = (await initEicar.json()) as { id: string; uploadUrl: string };

  expect(
    (
      await pageA.request.put(eicarReservation.uploadUrl, {
        headers: { 'Content-Type': 'text/plain' },
        data: eicarContent,
      })
    ).status(),
  ).toBe(204);

  expect(
    (
      await pageA.request.post(`/api/artifacts/uploads/${eicarReservation.id}/complete`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
        data: { sha256: eicarSha },
      })
    ).status(),
  ).toBe(200);

  expect(
    (
      await pageA.request.post(`/api/artifacts/${eicarReservation.id}/scan`, {
        headers: { 'X-CSRF-Token': accountA.csrfToken },
      })
    ).status(),
  ).toBe(202);

  let rejected: { status: string; scanResult?: string; downloadUrl?: string } = { status: '' };
  await expect
    .poll(
      async () => {
        const res = await pageA.request.get(`/api/artifacts/${eicarReservation.id}`);
        if (!res.ok()) return '';
        rejected = (await res.json()) as typeof rejected;
        return rejected.status;
      },
      { timeout: 20000, intervals: [300, 600, 1000] },
    )
    .toBe('REJECTED');

  expect(rejected.scanResult).toContain('INFECTED');
  expect(rejected.downloadUrl).toBeUndefined();

  await ctxA.close();
  await ctxB.close();
});
