const fs = require('node:fs');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

const desktopDir = path.resolve(__dirname, '..');

function runNodeScript(scriptRelativePath, extraArgs = []) {
  const scriptPath = path.join(desktopDir, scriptRelativePath);
  const res = spawnSync(process.execPath, [scriptPath, ...extraArgs], {
    cwd: desktopDir,
    stdio: 'inherit',
    shell: false
  });
  if (res.error) throw res.error;
  if (res.status !== 0) {
    throw new Error(`${scriptRelativePath} exited with code ${res.status}`);
  }
}

function main() {
  const withOllama = process.argv.includes('--with-ollama');

  console.log('[bear-lore] Fase 1/4: sync portable PostgreSQL 16 + pgvector...');
  runNodeScript('scripts/sync-postgres.cjs');

  console.log('[bear-lore] Fase 2/4: build core-api, bff and sync frontend...');
  runNodeScript('scripts/sync-binaries.cjs');

  console.log('[bear-lore] Fase 3/4: sync embedded LanguageTool + Java runtime...');
  runNodeScript('scripts/sync-languagetool.cjs');

  if (withOllama) {
    console.log('[bear-lore] Fase 4/4: sync embedded Ollama...');
    runNodeScript('scripts/sync-ollama.cjs');
  } else {
    const platformKey = `${process.platform}-${process.arch}`;
    fs.mkdirSync(path.join(desktopDir, 'resources', 'ollama', platformKey), { recursive: true });
    console.log('[bear-lore] Fase 4/4: skipping Ollama download (pass --with-ollama to bundle it)');
  }

  console.log('[bear-lore] build:all completed.');
}

main();
