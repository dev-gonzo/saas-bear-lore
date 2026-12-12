const fs = require('node:fs');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

const repoRoot = path.resolve(__dirname, '..', '..');
const desktopDir = path.resolve(__dirname, '..');
const binRootDir = path.join(desktopDir, 'resources', 'bin');
const frontendDestDir = path.join(desktopDir, 'resources', 'frontend');

const goTargets = [
  {
    name: 'core-api',
    projectDir: path.join(repoRoot, 'core-api'),
    packagePath: './cmd/core-api'
  },
  {
    name: 'bff',
    projectDir: path.join(repoRoot, 'bff'),
    packagePath: './cmd/bff'
  }
];

function binaryName(name, platform) {
  return platform === 'win32' ? `${name}.exe` : name;
}

function run(command, args, options) {
  const res = spawnSync(command, args, {
    stdio: 'inherit',
    shell: false,
    ...options
  });
  if (res.error) throw res.error;
  if (res.status !== 0) {
    throw new Error(`${command} ${args.join(' ')} exited with code ${res.status}`);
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

function buildGoBinaries() {
  const platformKey = `${process.platform}-${process.arch}`;
  const goos = process.platform === 'win32' ? 'windows' : process.platform;
  const goarch = process.arch === 'x64' ? 'amd64' : process.arch;
  const outDir = path.join(binRootDir, platformKey);

  fs.rmSync(outDir, { recursive: true, force: true });
  fs.mkdirSync(outDir, { recursive: true });

  const manifest = {
    platform: process.platform,
    arch: process.arch,
    goos,
    goarch,
    builtAt: new Date().toISOString(),
    binaries: {}
  };

  for (const target of goTargets) {
    const output = path.join(outDir, binaryName(target.name, process.platform));
    console.log(`[bear-lore] building ${target.name} (${platformKey}) -> ${output}`);
    run('go', ['build', '-o', output, target.packagePath], {
      cwd: target.projectDir,
      env: { ...process.env, GOOS: goos, GOARCH: goarch }
    });
    manifest.binaries[target.name] = { file: path.basename(output) };
  }

  fs.writeFileSync(path.join(outDir, 'manifest.json'), JSON.stringify(manifest, null, 2), 'utf8');
}

function buildAiEngineBinary() {
  const platformKey = `${process.platform}-${process.arch}`;
  const outDir = path.join(binRootDir, platformKey);
  const aiDir = path.join(repoRoot, 'ai-engine');
  const buildTmp = path.join(desktopDir, '.tmp-pyinstaller');
  const pythonCmd = process.platform === 'win32' ? 'python' : 'python3';

  fs.rmSync(buildTmp, { recursive: true, force: true });
  fs.mkdirSync(buildTmp, { recursive: true });

  console.log(`[bear-lore] building ai-engine (${platformKey}) -> ${path.join(outDir, binaryName('ai-engine', process.platform))}`);
  try {
    run(
      pythonCmd,
      [
        '-m',
        'PyInstaller',
        '--noconfirm',
        '--clean',
        '--onefile',
        '--name',
        'ai-engine',
        '--distpath',
        outDir,
        '--workpath',
        path.join(buildTmp, 'work'),
        '--specpath',
        buildTmp,
        '--paths',
        aiDir,
        '--collect-submodules',
        'app',
        path.join(aiDir, 'run_desktop.py')
      ],
      { cwd: aiDir }
    );
  } finally {
    fs.rmSync(buildTmp, { recursive: true, force: true });
  }
}

function syncFrontend() {
  const frontendDir = path.join(repoRoot, 'frontend');
  const distBrowserDir = path.join(frontendDir, 'dist', 'frontend', 'browser');
  if (!fs.existsSync(distBrowserDir)) {
    console.log('[bear-lore] building frontend...');
    const npmCmd = process.platform === 'win32' ? 'npm.cmd' : 'npm';
    run(npmCmd, ['run', 'build'], { cwd: frontendDir });
  }
  fs.rmSync(frontendDestDir, { recursive: true, force: true });
  copyDirRecursive(distBrowserDir, frontendDestDir);
  console.log(`[bear-lore] frontend synced to ${frontendDestDir}`);
}

function main() {
  buildGoBinaries();
  buildAiEngineBinary();
  syncFrontend();
}

main();
