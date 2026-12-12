const fs = require('node:fs');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const {
  getPostgresBinDir,
  getPostgresLibDir,
  getPostgresShareDir
} = require('./paths.cjs');

const POSTGRES_SUPERUSER = 'postgres';
const APP_DB_NAME = 'bear_lore';
const APP_DB_USER = 'bear_lore_app';
const RUNTIME_ROLE = 'bear_lore_runtime';

function exeName(name) {
  return process.platform === 'win32' ? `${name}.exe` : name;
}

function getPostgresEnv() {
  const env = { ...process.env };
  const libDir = getPostgresLibDir();
  if (process.platform === 'linux') {
    env.LD_LIBRARY_PATH = env.LD_LIBRARY_PATH ? `${libDir}:${env.LD_LIBRARY_PATH}` : libDir;
  }
  return env;
}

function requirePostgresBinaries() {
  const binDir = getPostgresBinDir();
  const libDir = getPostgresLibDir();
  const shareDir = getPostgresShareDir();

  const binaries = {
    initdb: path.join(binDir, exeName('initdb')),
    pgCtl: path.join(binDir, exeName('pg_ctl')),
    postgres: path.join(binDir, exeName('postgres')),
    psql: path.join(binDir, exeName('psql')),
    pgIsReady: path.join(binDir, exeName('pg_isready'))
  };

  const vectorLib = path.join(libDir, process.platform === 'win32' ? 'vector.dll' : 'vector.so');
  const vectorControl = path.join(shareDir, 'extension', 'vector.control');

  const missing = [];
  for (const filePath of [...Object.values(binaries), vectorLib, vectorControl]) {
    if (!fs.existsSync(filePath)) {
      missing.push(filePath);
    }
  }

  if (missing.length > 0) {
    throw new Error(
      `Portable PostgreSQL 16 + pgvector binaries not found. Run "npm run sync:postgres". Missing: ${missing.join(', ')}`
    );
  }

  return binaries;
}

function runSync(executable, args, options = {}) {
  const res = spawnSync(executable, args, {
    shell: false,
    encoding: 'utf8',
    windowsHide: true,
    env: getPostgresEnv(),
    ...options
  });

  if (res.error) {
    throw res.error;
  }
  if (res.status !== 0) {
    const details = [res.stdout, res.stderr].filter(Boolean).join('\n').trim();
    throw new Error(`${path.basename(executable)} ${args.join(' ')} exited with code ${res.status}${details ? `: ${details}` : ''}`);
  }
  return res;
}

function isProcessAlive(pid) {
  if (!Number.isInteger(pid) || pid <= 0) return false;
  try {
    process.kill(pid, 0);
    return true;
  } catch (err) {
    return err && err.code === 'EPERM';
  }
}

function cleanupOrphanPid(pgDataDir) {
  const pidFile = path.join(pgDataDir, 'postmaster.pid');
  if (!fs.existsSync(pidFile)) return;

  try {
    const content = fs.readFileSync(pidFile, 'utf8');
    const firstLine = content.split(/\r?\n/, 1)[0].trim();
    const pid = Number.parseInt(firstLine, 10);
    if (!isProcessAlive(pid)) {
      fs.unlinkSync(pidFile);
    }
  } catch {
    // Ignore and let pg_ctl decide
  }
}

function appendDesktopConfig(pgDataDir) {
  const confPath = path.join(pgDataDir, 'postgresql.conf');
  const marker = '# BEAR_LORE_DESKTOP_CONFIG';
  const existing = fs.existsSync(confPath) ? fs.readFileSync(confPath, 'utf8') : '';
  if (existing.includes(marker)) return;

  const desktopBlock = [
    '',
    marker,
    "listen_addresses = '127.0.0.1'",
    'max_connections = 30',
    'shared_buffers = 128MB',
    'work_mem = 8MB',
    'maintenance_work_mem = 64MB',
    'wal_level = minimal',
    'max_wal_senders = 0',
    'fsync = on',
    'synchronous_commit = on',
    'logging_collector = off',
    ''
  ].join('\n');

  fs.appendFileSync(confPath, desktopBlock, 'utf8');
}

function ensureClusterInitialized(binaries, pgDataDir) {
  const pgVersionFile = path.join(pgDataDir, 'PG_VERSION');
  if (!fs.existsSync(pgVersionFile)) {
    runSync(binaries.initdb, [
      '-D',
      pgDataDir,
      '-U',
      POSTGRES_SUPERUSER,
      '-E',
      'UTF8',
      '--locale=C',
      '-A',
      'trust'
    ]);
  }
  appendDesktopConfig(pgDataDir);
}

function waitForReady(binaries, port, timeoutMs = 15000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const res = spawnSync(
      binaries.pgIsReady,
      ['-h', '127.0.0.1', '-p', String(port), '-U', POSTGRES_SUPERUSER],
      { shell: false, windowsHide: true, env: getPostgresEnv() }
    );
    if (res.status === 0) {
      return;
    }
    Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 200);
  }
  throw new Error(`PostgreSQL did not become ready on 127.0.0.1:${port} within ${timeoutMs}ms`);
}

function runPsql(binaries, port, database, sql) {
  runSync(binaries.psql, [
    '-h',
    '127.0.0.1',
    '-p',
    String(port),
    '-U',
    POSTGRES_SUPERUSER,
    '-d',
    database,
    '-v',
    'ON_ERROR_STOP=1',
    '-c',
    sql
  ]);
}

function bootstrapDatabasesAndVector(binaries, port) {
  runPsql(
    binaries,
    port,
    'postgres',
    `DO $$
    BEGIN
      IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '${APP_DB_USER}') THEN
        CREATE ROLE ${APP_DB_USER} LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT;
      END IF;
      IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '${RUNTIME_ROLE}') THEN
        CREATE ROLE ${RUNTIME_ROLE} LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT;
      END IF;
    END $$;`
  );

  const dbCheck = runSync(binaries.psql, [
    '-h',
    '127.0.0.1',
    '-p',
    String(port),
    '-U',
    POSTGRES_SUPERUSER,
    '-d',
    'postgres',
    '-tAc',
    `SELECT 1 FROM pg_database WHERE datname = '${APP_DB_NAME}'`
  ]);

  if (dbCheck.stdout.trim() !== '1') {
    runPsql(binaries, port, 'postgres', `CREATE DATABASE ${APP_DB_NAME} OWNER ${APP_DB_USER};`);
  }

  runPsql(binaries, port, APP_DB_NAME, 'CREATE EXTENSION IF NOT EXISTS vector;');
  runPsql(binaries, port, APP_DB_NAME, 'REVOKE CREATE ON SCHEMA public FROM PUBLIC;');
  runPsql(binaries, port, APP_DB_NAME, `GRANT USAGE ON SCHEMA public TO ${RUNTIME_ROLE};`);
}

function stopPostgres(pgDataDir) {
  const binaries = requirePostgresBinaries();
  const pidFile = path.join(pgDataDir, 'postmaster.pid');
  if (!fs.existsSync(pidFile)) return;

  spawnSync(binaries.pgCtl, ['-D', pgDataDir, '-m', 'fast', '-w', '-t', '10', 'stop'], {
    shell: false,
    windowsHide: true,
    encoding: 'utf8',
    env: getPostgresEnv()
  });
}

function startPostgres({ dirs, port }) {
  const binaries = requirePostgresBinaries();
  const pgDataDir = dirs.pgData;
  const logFile = path.join(dirs.logs, 'postgres.log');

  cleanupOrphanPid(pgDataDir);
  ensureClusterInitialized(binaries, pgDataDir);

  runSync(
    binaries.pgCtl,
    [
      '-D',
      pgDataDir,
      '-l',
      logFile,
      '-o',
      `-p ${port} -h 127.0.0.1`,
      '-w',
      'start'
    ],
    // Detached/background postgres.exe inherits pipe handles if stdio is piped,
    // causing spawnSync on Windows to block indefinitely waiting for EOF.
    { stdio: 'ignore' }
  );

  waitForReady(binaries, port);
  bootstrapDatabasesAndVector(binaries, port);

  return {
    host: '127.0.0.1',
    port,
    database: APP_DB_NAME,
    user: APP_DB_USER,
    pgDataDir,
    logFile,
    databaseUrl: `postgresql://${APP_DB_USER}@127.0.0.1:${port}/${APP_DB_NAME}?sslmode=disable`,
    stop: () => stopPostgres(pgDataDir)
  };
}

module.exports = {
  APP_DB_NAME,
  APP_DB_USER,
  RUNTIME_ROLE,
  requirePostgresBinaries,
  startPostgres,
  stopPostgres
};
