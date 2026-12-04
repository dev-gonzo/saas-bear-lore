import { readFileSync } from 'node:fs';

export function readEnv(name: string): string {
  const line = readFileSync(process.env.E2E_ENV_FILE ?? '../.env', 'utf8')
    .split(/\r?\n/)
    .find((value) => value.startsWith(`${name}=`));
  if (!line) {
    throw new Error(`missing synthetic test setting: ${name}`);
  }
  return line.slice(name.length + 1);
}
