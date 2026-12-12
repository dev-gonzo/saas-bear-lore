const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {
  getCoreApiBinary,
  getBffBinary,
  getFrontendDistDir,
  getUserDataDirs
} = require('../electron/paths.cjs');
const { PREFERRED_PORTS, allocatePort } = require('../electron/ports.cjs');
const { startPostgres, stopPostgres } = require('../electron/postgres.cjs');
const { spawnReadyService } = require('../electron/processes.cjs');

async function main() {
  const tmpRoot = fs.mkdtempSync(path.join(os.tmpdir(), 'bear-lore-stack-smoke-'));
  const dirs = getUserDataDirs(tmpRoot);
  const systemKey = crypto.randomBytes(32).toString('hex');

  let pgHandle = null;
  let coreHandle = null;
  let bffHandle = null;

  try {
    const pgPort = await allocatePort(PREFERRED_PORTS.postgres);
    pgHandle = startPostgres({ dirs, port: pgPort });
    console.log(`[smoke] postgres ready at 127.0.0.1:${pgHandle.port}`);

    const corePort = await allocatePort(PREFERRED_PORTS.coreApi);
    coreHandle = await spawnReadyService({
      name: 'core-api',
      executable: getCoreApiBinary(),
      logFile: path.join(dirs.logs, 'core-api.log'),
      readyPrefix: 'BEAR_LORE_CORE_READY',
      env: {
        CORE_API_PORT: String(corePort),
        CORE_API_DATABASE_URL: pgHandle.databaseUrl,
        CORE_API_LOCAL_STORAGE_DIR: dirs.artifacts,
        CONTEXTUALIZATION_SYSTEM_KEY: systemKey,
        BEAR_LORE_LOG_LEVEL: 'info'
      }
    });
    console.log(`[smoke] core-api ready at ${coreHandle.ready.url}`);

    const bffPort = await allocatePort(PREFERRED_PORTS.bff);
    const aiPort = await allocatePort(PREFERRED_PORTS.aiEngine);
    bffHandle = await spawnReadyService({
      name: 'bff',
      executable: getBffBinary(),
      logFile: path.join(dirs.logs, 'bff.log'),
      readyPrefix: 'BEAR_LORE_BFF_READY',
      env: {
        BFF_PORT: String(bffPort),
        BFF_CORE_API_URL: coreHandle.ready.url,
        BFF_AI_ENGINE_URL: `http://127.0.0.1:${aiPort}`,
        BFF_FRONTEND_DIR: getFrontendDistDir(),
        BFF_STATE_DIR: dirs.config,
        BEAR_LORE_LOG_LEVEL: 'info'
      }
    });
    console.log(`[smoke] bff ready at ${bffHandle.ready.url}`);

    const meRes = await fetch(`${bffHandle.ready.url}/api/me`);
    if (!meRes.ok) throw new Error(`/api/me returned ${meRes.status}`);
    const meJson = await meRes.json();

    const wsRes = await fetch(`${bffHandle.ready.url}/api/workspaces`);
    if (!wsRes.ok) throw new Error(`/api/workspaces returned ${wsRes.status}`);
    const wsJson = await wsRes.json();

    const htmlRes = await fetch(`${bffHandle.ready.url}/`);
    if (!htmlRes.ok) throw new Error(`/ returned ${htmlRes.status}`);
    const html = await htmlRes.text();
    if (!html.includes('<app-root>')) {
      throw new Error('Root HTML does not contain <app-root>');
    }

    console.log(`[smoke] /api/me OK (${meJson.name}), /api/workspaces OK (${wsJson.items.length} items), frontend SPA OK`);
  } finally {
    if (bffHandle) bffHandle.stop();
    if (coreHandle) coreHandle.stop();
    if (pgHandle) stopPostgres(pgHandle.pgDataDir);
    fs.rmSync(tmpRoot, { recursive: true, force: true });
    console.log('[smoke] full stack stopped cleanly');
  }
}

main().catch((err) => {
  console.error(`[smoke] failed: ${err instanceof Error ? err.message : String(err)}`);
  process.exit(1);
});
