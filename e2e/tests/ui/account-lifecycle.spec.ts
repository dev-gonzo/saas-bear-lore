import { test, expect } from '@playwright/test';
import { loginWithCredentials, registerSyntheticAccountB, uniqueSuffix } from '../../fixtures/auth';
import { extractActionLink, waitForMailpitMessage } from '../../fixtures/mailpit';

test('UC-032: cadastro de conta verifica e-mail via Mailpit e rejeita duplicidade', async ({ page, context }) => {
  const accountB = await registerSyntheticAccountB(page);

  const meRes = await page.request.get('/api/me');
  expect(meRes.status()).toBe(200);
  await expect(meRes.json()).resolves.toMatchObject({ email: accountB.email });

  const duplicatePage = await context.newPage();
  await duplicatePage.goto('/auth/register');
  await duplicatePage.locator('input[name="firstName"]').fill('Duplicado');
  await duplicatePage.locator('input[name="lastName"]').fill('Teste');
  await duplicatePage.locator('input[name="email"]').fill(accountB.email);
  await duplicatePage.locator('input[name="username"]').fill(accountB.username);
  await duplicatePage.locator('input[name="password"]').fill(accountB.password);
  await duplicatePage.locator('input[name="password-confirm"]').fill(accountB.password);
  await duplicatePage.getByRole('button', { name: /register/i }).click();

  await expect(duplicatePage).toHaveURL(/8081/);
  await expect(duplicatePage.locator('body')).toContainText(/already exists|já existe/i);
  await duplicatePage.close();
});

test('UC-033: recuperação de senha via Mailpit rejeita token inválido e aceita token válido', async ({ browser }) => {
  const setupContext = await browser.newContext();
  const setupPage = await setupContext.newPage();
  const account = await registerSyntheticAccountB(setupPage);
  await setupContext.close();

  const recoverContext = await browser.newContext();
  const page = await recoverContext.newPage();

  await page.goto('/auth/recover');
  await page.locator('input[name="username"]').fill(account.email);
  await page.getByRole('button', { name: /submit/i }).click();

  const resetEmail = await waitForMailpitMessage(page.request, account.email, /reset password/i);
  const validResetLink = extractActionLink(resetEmail, '/login-actions/');

  const invalidLink = validResetLink.replace(/key=[^&]+/, 'key=invalid-token-e2e');
  await page.goto(invalidLink === validResetLink ? `${validResetLink}invalid` : invalidLink);
  await expect(page.locator('body')).toContainText(/expired|invalid|action expired|link|error/i);

  const newPassword = `BearLoreReset!${uniqueSuffix()}`;
  await page.goto(validResetLink);
  await page.locator('input[name="password-new"]').fill(newPassword);
  await page.locator('input[name="password-confirm"]').fill(newPassword);
  await page.getByRole('button', { name: /submit/i }).click();

  const proceedLink = page.getByRole('link', { name: /click here to proceed/i });
  if (await proceedLink.isVisible({ timeout: 2000 }).catch(() => false)) {
    await proceedLink.click();
  }

  await recoverContext.close();

  const verifyContext = await browser.newContext();
  const verifyPage = await verifyContext.newPage();
  const session = await loginWithCredentials(verifyPage, account.username, newPassword);
  expect(session.email).toBe(account.email);
  await verifyContext.close();
});
