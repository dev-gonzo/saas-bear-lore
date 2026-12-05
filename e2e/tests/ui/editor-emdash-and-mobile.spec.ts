import { test, expect } from '@playwright/test';
import { loginAccountA } from '../../fixtures/auth';

test('UC-276 / UC-277 / UC-271: travessão pelo botão, atalho Ctrl+Alt+- e layout móvel sem rolagem horizontal', async ({ page }) => {
  await loginAccountA(page);

  await page.getByRole('button', { name: /Manuscritos/i }).click();
  const textarea = page.getByLabel('Texto da cena');
  await textarea.fill('Olá ');

  // UC-276: Click toolbar button inserts U+2014 once
  await page.getByTestId('insert-emdash-btn').click();
  await expect(textarea).toHaveValue('Olá \u2014');

  // UC-277: Shortcut Ctrl+Alt+- inserts U+2014 once inside editor
  await textarea.press('Control+Alt+Minus');
  await expect(textarea).toHaveValue('Olá \u2014\u2014');

  // UC-271: Mobile viewport has no horizontal overflow
  await page.setViewportSize({ width: 390, height: 844 });
  const hasHorizontalOverflow = await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);
  expect(hasHorizontalOverflow).toBe(false);
});
