import { expect, type APIRequestContext } from '@playwright/test';

export interface MailpitMessage {
  ID: string;
  Subject: string;
  Text: string;
  HTML: string;
  To: Array<{ Address: string }>;
}

interface MailpitSummary {
  ID: string;
  Subject: string;
  To: Array<{ Address: string }>;
}

export async function waitForMailpitMessage(
  request: APIRequestContext,
  recipientEmail: string,
  subjectPattern?: RegExp,
): Promise<MailpitMessage> {
  const target = recipientEmail.toLowerCase();
  let matchedId = '';

  await expect
    .poll(
      async () => {
        const res = await request.get('/mailpit/api/v1/messages');
        if (!res.ok()) return '';
        const body = (await res.json()) as { messages?: MailpitSummary[] };
        const match = (body.messages ?? []).find((msg) => {
          const toMatch = msg.To?.some((addr) => addr.Address.toLowerCase() === target);
          const subjMatch = subjectPattern ? subjectPattern.test(msg.Subject) : true;
          return toMatch && subjMatch;
        });
        matchedId = match?.ID ?? '';
        return matchedId;
      },
      { timeout: 15000, intervals: [300, 600, 1000] },
    )
    .not.toBe('');

  const detailRes = await request.get(`/mailpit/api/v1/message/${matchedId}`);
  expect(detailRes.ok()).toBeTruthy();
  return (await detailRes.json()) as MailpitMessage;
}

export function extractActionLink(message: MailpitMessage, pathHint = '/login-actions/'): string {
  const raw = message.Text || message.HTML || '';
  const normalized = raw.replaceAll('&amp;', '&');
  const match = normalized.match(/https?:\/\/[^\s"'<>]+/g)?.find((url) => url.includes(pathHint));
  if (!match) {
    throw new Error(`No link matching "${pathHint}" found in email "${message.Subject}"`);
  }
  return match;
}
