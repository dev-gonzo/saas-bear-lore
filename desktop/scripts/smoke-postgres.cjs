const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { getUserDataDirs, getPostgresBinDir } = require('../electron/paths.cjs');
const { PREFERRED_PORTS, allocatePort } = require('../electron/ports.cjs');
const { startPostgres, stopPostgres } = require('../electron/postgres.cjs');

async function main() {
  const tmpRoot = fs.mkdtempSync(path.join(os.tmpdir(), 'bear-lore-pg-smoke-'));
  const dirs = getUserDataDirs(tmpRoot);
  let pgHandle = null;

  try {
    const port = await allocatePort(PREFERRED_PORTS.postgres);
    console.log(`[smoke] starting portable PostgreSQL on 127.0.0.1:${port}...`);
    pgHandle = startPostgres({ dirs, port });

    const psqlExe = path.join(getPostgresBinDir(), process.platform === 'win32' ? 'psql.exe' : 'psql');
    const check = spawnSync(
      psqlExe,
      [
        '-h',
        '127.0.0.1',
        '-p',
        String(pgHandle.port),
        '-U',
        'postgres',
        '-d',
        pgHandle.database,
        '-tAc',
        "SELECT extversion FROM pg_extension WHERE extname = 'vector';"
      ],
      { shell: false, encoding: 'utf8', windowsHide: true }
    );

    if (check.status !== 0) {
      throw new Error(`psql check failed: ${check.stderr}`);
    }

    const vectorVersion = check.stdout.trim();
    if (!vectorVersion) {
      throw new Error('pgvector extension is not installed in bear_lore database');
    }

    console.log(`[smoke] PostgreSQL OK (port=${pgHandle.port}, db=${pgHandle.database}, pgvector=${vectorVersion})`);
  } finally {
    if (pgHandle) {
      stopPostgres(pgHandle.pgDataDir);
      console.log('[smoke] PostgreSQL stopped cleanly');
    }
    fs.rmSync(tmpRoot, { recursive: true, force: true });
  }
}

main().catch((err) => {
  console.error(`[smoke] failed: ${err instanceof Error ? err.message : String(err)}`);
  process.exit(1);
});
