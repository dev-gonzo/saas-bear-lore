import { test, expect } from '@playwright/test';
test('UC-010/011/014/015: origem pública responde aos health checks', async ({ request }) => {
  for (const path of ['/health/live','/health/ready']) { const response = await request.get(path); expect(response.ok()).toBeTruthy(); }
});
