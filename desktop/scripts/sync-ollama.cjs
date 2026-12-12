const fs = require('node:fs');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { getOllamaBinary, getPlatformKey, getResourcesRoot } = require('../electron/paths.cjs');

const OLLAMA_VERSION = '0.9.0';
const DOWNLOAD_URLS = {
  'win32-x64': `https://github.com/ollama/ollama/releases/download/v${OLLAMA_VERSION}/ollama-windows-amd64.zip`,
  'linux-x64': `https://github.com/ollama/ollama/releases/download/v${OLLAMA_VERSION}/ollama-linux-amd64.tgz`
};

async function downloadFile(url, destPath) {
  console.log(`[bear-lore] downloading ${url}`);
  const curlRes = spawnSync('curl.exe', ['-L', '-f', '-sS', '-o', destPath, url], {
    stdio: 'inherit',
    shell: false
  });
  if (!curlRes.error && curlRes.status === 0 && fs.existsSync(destPath)) {
    return;
  }
  const res = await fetch(url, { redirect: 'follow' });
  if (!res.ok) {
    throw new Error(`Download failed (${res.status} ${res.statusText}): ${url}`);
  }
  const buffer = Buffer.from(await res.arrayBuffer());
  fs.writeFileSync(destPath, buffer);
}

function extractArchive(archivePath, destDir) {
  fs.mkdirSync(destDir, { recursive: true });
  const res = spawnSync('tar', ['-xf', archivePath, '-C', destDir], {
    stdio: 'inherit',
    shell: false
  });
  if (res.error) throw res.error;
  if (res.status !== 0) {
    throw new Error(`tar -xf exited with code ${res.status}`);
  }
}

async function main() {
  const force = process.argv.includes('--force');
  const platformKey = getPlatformKey();
  const targetBin = getOllamaBinary();
  const targetDir = path.join(getResourcesRoot(), 'ollama', platformKey);

  if (!force && fs.existsSync(targetBin)) {
    console.log(`[bear-lore] embedded Ollama already present at ${targetBin}`);
    return;
  }

  const url = DOWNLOAD_URLS[platformKey];
  if (!url) {
    throw new Error(`Unsupported platform for automated Ollama sync: ${platformKey}`);
  }

  const tmpDir = path.resolve(__dirname, '..', '.tmp-ollama-sync');
  fs.rmSync(tmpDir, { recursive: true, force: true });
  fs.mkdirSync(tmpDir, { recursive: true });

  try {
    const archivePath = process.env.BEAR_LORE_OLLAMA_ARCHIVE || path.join(tmpDir, path.basename(url));
    if (!process.env.BEAR_LORE_OLLAMA_ARCHIVE) {
      await downloadFile(url, archivePath);
    }
    fs.rmSync(targetDir, { recursive: true, force: true });
    extractArchive(archivePath, targetDir);

    // Some archives extract under bin/ollama(.exe)
    const nestedBin = path.join(targetDir, 'bin', path.basename(targetBin));
    if (!fs.existsSync(targetBin) && fs.existsSync(nestedBin)) {
      fs.copyFileSync(nestedBin, targetBin);
    }

    if (!fs.existsSync(targetBin)) {
      throw new Error(`Ollama binary not found after extraction in ${targetDir}`);
    }
    console.log(`[bear-lore] embedded Ollama ready at ${targetBin}`);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
}

main().catch((err) => {
  console.error(`[bear-lore] sync:ollama failed: ${err instanceof Error ? err.message : String(err)}`);
  process.exit(1);
});
