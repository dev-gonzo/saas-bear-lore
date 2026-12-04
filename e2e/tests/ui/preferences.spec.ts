import { test, expect } from '@playwright/test';

test('UC-045/046: preferências de idioma e tema sobrevivem à recarga', async ({ page }) => {
  await page.goto('/');
  await page.evaluate(() => {
    localStorage.setItem('bear-lore.locale', 'en');
    localStorage.setItem('bear-lore.theme', 'light');
  });
  await page.reload();
  await expect.poll(() => page.evaluate(() => document.documentElement.lang)).toBe('en');
  await expect.poll(() => page.evaluate(() => document.documentElement.dataset.theme)).toBe('light');
  await expect.poll(() => page.evaluate(() => localStorage.getItem('bear-lore.locale'))).toBe('en');
  await expect.poll(() => page.evaluate(() => localStorage.getItem('bear-lore.theme'))).toBe('light');
});
