const crypto = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const { Readable } = require('node:stream');
const { pipeline } = require('node:stream/promises');
const { spawnSync } = require('node:child_process');

const desktopDir = path.resolve(__dirname, '..');
const platform = process.platform;
const arch = process.arch;
const platformKey = `${platform}-${arch}`;
const languageToolVersion = '6.6';
const temurinRelease = '17.0.20.1+1';
const languageToolSha256 = '53600506b399bb5ffe1e4c8dec794fd378212f14aaf38ccef9b6f89314d11631';
const destination = path.join(desktopDir, 'resources', 'languagetool', platformKey);
const cacheDir = path.join(desktopDir, '.cache', 'languagetool');

function run(command, args, options = {}) {
  const result = spawnSync(command, args, { stdio: 'inherit', shell: false, ...options });
  if (result.error) throw result.error;
  if (result.status !== 0) throw new Error(`${command} exited with code ${result.status}`);
}

async function download(url, targetPath, expectedSha256) {
  fs.mkdirSync(path.dirname(targetPath), { recursive: true });
  if (!fs.existsSync(targetPath) || await sha256(targetPath) !== expectedSha256) {
    fs.rmSync(targetPath, { force: true });
    const response = await fetch(url, { redirect: 'follow' });
    if (!response.ok || !response.body) throw new Error(`Download failed (${response.status}): ${url}`);
    await pipeline(Readable.fromWeb(response.body), fs.createWriteStream(targetPath));
  }
  const actual = await sha256(targetPath);
  if (actual !== expectedSha256) {
    fs.rmSync(targetPath, { force: true });
    throw new Error(`SHA-256 inválido para ${path.basename(targetPath)}.`);
  }
}

function sha256(filePath) {
  return new Promise((resolve, reject) => {
    const hash = crypto.createHash('sha256');
    const input = fs.createReadStream(filePath);
    input.on('error', reject);
    input.on('data', (chunk) => hash.update(chunk));
    input.on('end', () => resolve(hash.digest('hex')));
  });
}

function extractZip(zipPath, outputDir) {
  fs.mkdirSync(outputDir, { recursive: true });
  const python = platform === 'win32' ? 'python' : 'python3';
  const script = 'import sys, zipfile; zipfile.ZipFile(sys.argv[1]).extractall(sys.argv[2])';
  run(python, ['-c', script, zipPath, outputDir]);
}

function findJavaHome(root) {
  const javaName = platform === 'win32' ? 'java.exe' : 'java';
  const pending = [root];
  while (pending.length) {
    const current = pending.pop();
    if (fs.existsSync(path.join(current, 'bin', javaName))) return current;
    for (const entry of fs.readdirSync(current, { withFileTypes: true })) {
      if (entry.isDirectory()) pending.push(path.join(current, entry.name));
    }
  }
  return null;
}

function findLanguageToolHome(root) {
  const pending = [root];
  while (pending.length) {
    const current = pending.pop();
    if (fs.existsSync(path.join(current, 'languagetool-server.jar'))) return current;
    for (const entry of fs.readdirSync(current, { withFileTypes: true })) {
      if (entry.isDirectory()) pending.push(path.join(current, entry.name));
    }
  }
  return null;
}

async function getTemurinPackage() {
  const os = platform === 'win32' ? 'windows' : platform;
  const archive = platform === 'win32' ? 'zip' : 'tar.gz';
  const name = `OpenJDK17U-jre_${arch}_${os}_hotspot_17.0.20.1_1.${archive}`;
  const checksums = {
    'windows-x64': 'bc21a93923103cdaac93ee337b0ae4365e739fde36df823dd456bc67c8a9d352',
    'linux-x64': '0b2b640e3046b64c8ec504de0ab9d91bb5610182bda21fad454681ce54d45a62'
  };
  const checksum = checksums[`${os}-${arch}`];
  if (!checksum) throw new Error(`Pacote Temurin ${temurinRelease} não configurado para ${platformKey}.`);
  const release = `jdk-${temurinRelease.replace('+', '%2B')}`;
  const link = `https://github.com/adoptium/temurin17-binaries/releases/download/${release}/${name}`;
  return { name, link, checksum };
}

async function main() {
  if (!['win32-x64', 'linux-x64'].includes(platformKey)) {
    throw new Error(`LanguageTool embutido não está configurado para ${platformKey}.`);
  }
  const bundledServer = path.join(destination, `LanguageTool-${languageToolVersion}`, 'languagetool-server.jar');
  const bundledJava = path.join(destination, 'jre', 'bin', platform === 'win32' ? 'java.exe' : 'java');
  if (fs.existsSync(bundledServer) && fs.existsSync(bundledJava)) {
    console.log(`[bear-lore] LanguageTool ${languageToolVersion} + Temurin já estão disponíveis em ${destination}`);
    return;
  }
  fs.mkdirSync(cacheDir, { recursive: true });
  const languageToolZip = path.join(cacheDir, `LanguageTool-${languageToolVersion}.zip`);
  await download(
    `https://languagetool.org/download/LanguageTool-${languageToolVersion}.zip`,
    languageToolZip,
    languageToolSha256
  );
  const jrePackage = await getTemurinPackage();
  const jreArchive = path.join(cacheDir, jrePackage.name);
  await download(jrePackage.link, jreArchive, jrePackage.checksum);

  const staging = path.join(cacheDir, 'staging');
  fs.rmSync(staging, { recursive: true, force: true });
  fs.mkdirSync(staging, { recursive: true });
  extractZip(languageToolZip, path.join(staging, 'languagetool'));
  const javaStaging = path.join(staging, 'java');
  fs.mkdirSync(javaStaging, { recursive: true });
  if (jrePackage.name.endsWith('.zip')) extractZip(jreArchive, javaStaging);
  else run('tar', ['-xzf', jreArchive, '-C', javaStaging]);

  const serverDir = findLanguageToolHome(path.join(staging, 'languagetool'));
  if (!serverDir) {
    throw new Error('O pacote LanguageTool não contém languagetool-server.jar.');
  }
  const javaHome = findJavaHome(javaStaging);
  if (!javaHome) throw new Error('O pacote Temurin não contém o executável Java.');

  fs.rmSync(destination, { recursive: true, force: true });
  fs.mkdirSync(path.dirname(destination), { recursive: true });
  fs.mkdirSync(destination, { recursive: true });
  fs.cpSync(serverDir, path.join(destination, `LanguageTool-${languageToolVersion}`), { recursive: true });
  fs.cpSync(javaHome, path.join(destination, 'jre'), { recursive: true });
  if (platform !== 'win32') fs.chmodSync(path.join(destination, 'jre', 'bin', 'java'), 0o755);
  fs.rmSync(staging, { recursive: true, force: true });
  fs.rmSync(cacheDir, { recursive: true, force: true });
  console.log(`[bear-lore] LanguageTool ${languageToolVersion} + Temurin ${temurinRelease} prontos em ${destination}`);
}

main().catch((error) => {
  console.error(`[bear-lore] Falha ao preparar LanguageTool: ${error.message}`);
  process.exitCode = 1;
});
