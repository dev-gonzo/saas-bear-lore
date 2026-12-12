const fs = require('node:fs');
const http = require('node:http');
const { spawn } = require('node:child_process');
const { getLanguageToolJavaBinary, getLanguageToolServerDir } = require('./paths.cjs');
const { stopChild } = require('./processes.cjs');

function getStatusCode(url) {
  return new Promise((resolve) => {
    const req = http.get(url, { timeout: 1800 }, (res) => {
      res.resume();
      resolve(res.statusCode || 0);
    });
    req.once('timeout', () => {
      req.destroy();
      resolve(0);
    });
    req.once('error', () => resolve(0));
  });
}

async function startLanguageTool({ port, logFile, timeoutMs = 90000 }) {
  const java = getLanguageToolJavaBinary();
  const serverDir = getLanguageToolServerDir();
  const serverJar = `${serverDir}/languagetool-server.jar`;
  if (!fs.existsSync(java) || !fs.existsSync(serverJar)) {
    throw new Error('LanguageTool ou Java embutido não foi encontrado nos recursos do aplicativo.');
  }

  const logStream = fs.createWriteStream(logFile, { flags: 'a' });
  const child = spawn(java, [
    '-Xms128m',
    '-Xmx1024m',
    '-cp',
    'languagetool-server.jar',
    'org.languagetool.server.HTTPServer',
    '--port',
    String(port)
  ], {
    cwd: serverDir,
    env: { ...process.env, LANG: 'pt_BR.UTF-8' },
    shell: false,
    windowsHide: true,
    stdio: ['ignore', 'pipe', 'pipe']
  });

  let stderrTail = '';
  let exitInfo = null;
  const append = (chunk) => logStream.write(chunk);
  child.stdout.on('data', append);
  child.stderr.on('data', (chunk) => {
    append(chunk);
    stderrTail = (stderrTail + chunk.toString('utf8')).slice(-4000);
  });
  child.once('error', (err) => { exitInfo = err; });
  child.once('exit', (code, signal) => { exitInfo = new Error(`LanguageTool saiu (code=${code}, signal=${signal})`); });

  const url = `http://127.0.0.1:${port}`;
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (await getStatusCode(`${url}/v2/languages`) === 200) {
      return {
        url,
        child,
        stop: () => {
          stopChild(child);
          logStream.end();
        }
      };
    }
    if (exitInfo || child.exitCode !== null) {
      stopChild(child);
      logStream.end();
      throw new Error(`${exitInfo?.message || 'LanguageTool encerrou antes de ficar pronto.'}${stderrTail ? `\n${stderrTail}` : ''}`);
    }
    await new Promise((resolve) => setTimeout(resolve, 400));
  }

  stopChild(child);
  logStream.end();
  throw new Error(`LanguageTool não ficou pronto em ${timeoutMs}ms.${stderrTail ? `\n${stderrTail}` : ''}`);
}

module.exports = { startLanguageTool };
