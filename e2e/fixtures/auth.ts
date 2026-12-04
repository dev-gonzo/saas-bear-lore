import { expect, type Page } from '@playwright/test';
import { readEnv } from './env';
import { extractActionLink, waitForMailpitMessage } from './mailpit';

export interface SyntheticSession {
  username: string;
  email: string;
  password: string;
  subject: string;
  csrfToken: string;
}

export function uniqueSuffix(): string {
  return `${Date.now()}-${Math.random().toString(16).slice(2, 8)}`;
}

export async function loginWithCredentials(page: Page, username: string, password: string): Promise<SyntheticSession> {
  await page.goto('/auth/login');
  await page.locator('input[name="username"]').fill(username);
  await page.locator('input[name="password"]').fill(password);
  await page.getByRole('button', { name: 'Sign In' }).click();
  await expect(page).toHaveURL(/\/$/);

  const [techRes, meRes] = await Promise.all([
    page.request.get('/api/technical/session'),
    page.request.get('/api/me'),
  ]);
  expect(techRes.status()).toBe(200);
  expect(meRes.status()).toBe(200);
  const tech = (await techRes.json()) as { subject: string; csrfToken: string };
  const me = (await meRes.json()) as { email: string };
  return {
    username,
    email: me.email,
    password,
    subject: tech.subject,
    csrfToken: tech.csrfToken,
  };
}

export async function loginAccountA(page: Page): Promise<SyntheticSession> {
  return loginWithCredentials(
    page,
    readEnv('KEYCLOAK_FIXTURE_USERNAME'),
    readEnv('KEYCLOAK_FIXTURE_USER_PASSWORD'),
  );
}

export async function registerSyntheticAccountB(
  page: Page,
  overrides?: Partial<{ username: string; email: string; password: string }>,
): Promise<SyntheticSession> {
  const suffix = uniqueSuffix();
  const username = overrides?.username ?? `e2e-user-b-${suffix}`;
  const email = overrides?.email ?? `${username}@bear-lore.local`;
  const password = overrides?.password ?? `BearLore!${suffix}`;

  await page.goto('/auth/register');
  await page.locator('input[name="firstName"]').fill('Escritor');
  await page.locator('input[name="lastName"]').fill('Sintetico B');
  await page.locator('input[name="email"]').fill(email);
  await page.locator('input[name="username"]').fill(username);
  await page.locator('input[name="password"]').fill(password);
  await page.locator('input[name="password-confirm"]').fill(password);
  await page.getByRole('button', { name: /register/i }).click();

  const verificationEmail = await waitForMailpitMessage(page.request, email, /verify email/i);
  const verifyLink = extractActionLink(verificationEmail, '/login-actions/');
  await page.goto(verifyLink);

  const proceedLink = page.getByRole('link', { name: /click here to proceed/i });
  if (await proceedLink.isVisible({ timeout: 2000 }).catch(() => false)) {
    await proceedLink.click();
  }

  if (!/localhost(?::8080)?\/$/.test(page.url())) {
    return loginWithCredentials(page, username, password);
  }

  const [techRes, meRes] = await Promise.all([
    page.request.get('/api/technical/session'),
    page.request.get('/api/me'),
  ]);
  expect(techRes.status()).toBe(200);
  expect(meRes.status()).toBe(200);
  const tech = (await techRes.json()) as { subject: string; csrfToken: string };
  const me = (await meRes.json()) as { email: string };
  return {
    username,
    email: me.email,
    password,
    subject: tech.subject,
    csrfToken: tech.csrfToken,
  };
}
