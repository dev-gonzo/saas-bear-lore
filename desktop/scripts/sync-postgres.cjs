const fs = require('node:fs');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { getPlatformKey, getPostgresRootDir } = require('../electron/paths.cjs');
const { requirePostgresBinaries } = require('../electron/postgres.cjs');

// Pinned PostgreSQL 16 + pgvector 0.8.0 versions for reproducible portable builds.
const PG_VERSION = '16.6-1';
const PGVECTOR_TAG = '0.8.7';

const DOWNLOAD_URLS = {
  'win32-x64': {
    postgresZip: `https://get.enterprisedb.com/postgresql/postgresql-${PG_VERSION}-windows-x64-binaries.zip`,
    pgvectorZip: `https://github.com/andreiramani/pgvector_pgsql_windows/releases/download/${PGVECTOR_TAG}/vector.v${PGVECTOR_TAG}-pg16.zip`
  }
};

function hasAllBinaries() {
  try {
    requirePostgresBinaries();
    return true;
  } catch {
    return false;
  }
}

async function downloadFile(url, destPath) {
  console.log(`[bear-lore] downloading ${url}`);
  const res = await fetch(url, { redirect: 'follow' });
  if (!res.ok) {
    throw new Error(`Download failed (${res.status} ${res.statusText}): ${url}`);
  }
  const buffer = Buffer.from(await res.arrayBuffer());
  fs.writeFileSync(destPath, buffer);
}

function extractZipWindows(zipPath, destDir) {
  fs.mkdirSync(destDir, { recursive: true });
  const tarRes = spawnSync('tar', ['-xf', zipPath, '-C', destDir], {
    stdio: 'inherit',
    shell: false
  });
  if (!tarRes.error && tarRes.status === 0) {
    return;
  }

  const res = spawnSync(
    'powershell',
    [
      '-NoProfile',
      '-NonInteractive',
      '-Command',
      `Expand-Archive -LiteralPath '${zipPath.replace(/'/g, "''")}' -DestinationPath '${destDir.replace(/'/g, "''")}' -Force`
    ],
    { stdio: 'inherit', shell: false }
  );
  if (res.error) throw res.error;
  if (res.status !== 0) {
    throw new Error(`Expand-Archive exited with code ${res.status}`);
  }
}

function copyDirRecursive(src, dest) {
  fs.mkdirSync(dest, { recursive: true });
  for (const entry of fs.readdirSync(src, { withFileTypes: true })) {
    const srcPath = path.join(src, entry.name);
    const destPath = path.join(dest, entry.name);
    if (entry.isDirectory()) {
      copyDirRecursive(srcPath, destPath);
    } else {
      fs.copyFileSync(srcPath, destPath);
    }
  }
}

async function syncWin32X64(targetDir) {
  const tmpDir = path.resolve(__dirname, '..', '.tmp-pg-sync');
  fs.rmSync(tmpDir, { recursive: true, force: true });
  fs.mkdirSync(tmpDir, { recursive: true });

  try {
    const pgZip = process.env.BEAR_LORE_PG_ZIP || path.join(tmpDir, 'postgres.zip');
    const vecZip = process.env.BEAR_LORE_PGVECTOR_ZIP || path.join(tmpDir, 'pgvector.zip');

    if (!process.env.BEAR_LORE_PG_ZIP) {
      await downloadFile(DOWNLOAD_URLS['win32-x64'].postgresZip, pgZip);
    }
    if (!process.env.BEAR_LORE_PGVECTOR_ZIP) {
      await downloadFile(DOWNLOAD_URLS['win32-x64'].pgvectorZip, vecZip);
    }

    const pgExtract = path.join(tmpDir, 'pg');
    const vecExtract = path.join(tmpDir, 'vec');
    extractZipWindows(pgZip, pgExtract);
    extractZipWindows(vecZip, vecExtract);

    const pgsqlRoot = fs.existsSync(path.join(pgExtract, 'pgsql'))
      ? path.join(pgExtract, 'pgsql')
      : pgExtract;

    fs.rmSync(targetDir, { recursive: true, force: true });
    for (const sub of ['bin', 'lib', 'share']) {
      const srcSub = path.join(pgsqlRoot, sub);
      if (fs.existsSync(srcSub)) {
        copyDirRecursive(srcSub, path.join(targetDir, sub));
      }
    }

    // Overlay pgvector files (lib/vector.dll + share/extension/vector*)
    for (const sub of ['lib', 'share']) {
      const srcVecSub = path.join(vecExtract, sub);
      if (fs.existsSync(srcVecSub)) {
        copyDirRecursive(srcVecSub, path.join(targetDir, sub));
      }
    }
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
}

async function main() {
  const force = process.argv.includes('--force');
  const platformKey = getPlatformKey();
  const targetDir = getPostgresRootDir();

  if (!force && hasAllBinaries()) {
    console.log(`[bear-lore] portable PostgreSQL 16 + pgvector already present at ${targetDir}`);
    return;
  }

  if (platformKey !== 'win32-x64') {
    throw new Error(
      `Automated sync for ${platformKey} is not configured yet. Place portable PostgreSQL 16 + pgvector (bin/, lib/, share/) in ${targetDir}`
    );
  }

  await syncWin32X64(targetDir);
  requirePostgresBinaries();
  console.log(`[bear-lore] portable PostgreSQL 16 + pgvector ready at ${targetDir}`);
}

main().catch((err) => {
  console.error(`[bear-lore] sync:postgres failed: ${err instanceof Error ? err.message : String(err)}`);
  process.exit(1);
});
