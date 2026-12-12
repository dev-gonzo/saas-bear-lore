const fs = require('node:fs');
const path = require('node:path');

function getPlatformKey() {
  return `${process.platform}-${process.arch}`;
}

function getResourcesRoot() {
  if (process.resourcesPath && fs.existsSync(path.join(process.resourcesPath, 'postgres'))) {
    return process.resourcesPath;
  }
  return path.resolve(__dirname, '..', 'resources');
}

function getBinDir() {
  return path.join(getResourcesRoot(), 'bin', getPlatformKey());
}

function exeName(name) {
  return process.platform === 'win32' ? `${name}.exe` : name;
}

function getCoreApiBinary() {
  return path.join(getBinDir(), exeName('core-api'));
}

function getBffBinary() {
  return path.join(getBinDir(), exeName('bff'));
}

function getAiEngineBinary() {
  return path.join(getBinDir(), exeName('ai-engine'));
}

function getOllamaBinary() {
  return path.join(getResourcesRoot(), 'ollama', getPlatformKey(), exeName('ollama'));
}

function getLanguageToolRootDir() {
  return path.join(getResourcesRoot(), 'languagetool', getPlatformKey());
}

function getLanguageToolServerDir() {
  return path.join(getLanguageToolRootDir(), 'LanguageTool-6.6');
}

function getLanguageToolJavaBinary() {
  return path.join(getLanguageToolRootDir(), 'jre', 'bin', exeName('java'));
}

function getRepoAiEngineDir() {
  return path.resolve(__dirname, '..', '..', 'ai-engine');
}

function getFrontendDistDir() {
  return path.join(getResourcesRoot(), 'frontend');
}

function getPostgresRootDir() {
  return path.join(getResourcesRoot(), 'postgres', getPlatformKey());
}

function getPostgresBinDir() {
  return path.join(getPostgresRootDir(), 'bin');
}

function getPostgresLibDir() {
  return path.join(getPostgresRootDir(), 'lib');
}

function getPostgresShareDir() {
  return path.join(getPostgresRootDir(), 'share');
}

function getUserDataDirs(userDataRoot) {
  const dirs = {
    root: userDataRoot,
    pgData: path.join(userDataRoot, 'pgdata'),
    artifacts: path.join(userDataRoot, 'artifacts'),
    ollamaModels: path.join(userDataRoot, 'ollama-models'),
    config: path.join(userDataRoot, 'config'),
    logs: path.join(userDataRoot, 'logs')
  };

  for (const dir of Object.values(dirs)) {
    fs.mkdirSync(dir, { recursive: true });
  }

  return dirs;
}

module.exports = {
  getPlatformKey,
  getResourcesRoot,
  getBinDir,
  getCoreApiBinary,
  getBffBinary,
  getAiEngineBinary,
  getOllamaBinary,
  getLanguageToolRootDir,
  getLanguageToolServerDir,
  getLanguageToolJavaBinary,
  getRepoAiEngineDir,
  getFrontendDistDir,
  getPostgresRootDir,
  getPostgresBinDir,
  getPostgresLibDir,
  getPostgresShareDir,
  getUserDataDirs
};
