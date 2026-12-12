const fs = require('node:fs');
const { spawn, spawnSync } = require('node:child_process');

function stopChild(child) {
  if (!child || child.exitCode !== null || child.killed) {
    return;
  }

  if (process.platform === 'win32' && child.pid) {
    spawnSync('taskkill', ['/PID', String(child.pid), '/T', '/F'], {
      stdio: 'ignore',
      shell: false,
      windowsHide: true
    });
    return;
  }

  child.kill('SIGTERM');
}

function spawnReadyService({ name, executable, args = [], env = {}, logFile, readyPrefix, timeoutMs = 25000 }) {
  return new Promise((resolve, reject) => {
    const logStream = fs.createWriteStream(logFile, { flags: 'a' });
    const child = spawn(executable, args, {
      env: { ...process.env, ...env },
      shell: false,
      windowsHide: true,
      stdio: ['ignore', 'pipe', 'pipe']
    });

    let settled = false;
    let stdoutBuffer = '';
    let stderrTail = '';

    const timer = setTimeout(() => {
      if (settled) return;
      settled = true;
      stopChild(child);
      logStream.end();
      reject(new Error(`${name} did not emit ${readyPrefix} within ${timeoutMs}ms${stderrTail ? `\n${stderrTail}` : ''}`));
    }, timeoutMs);

    child.stdout.on('data', (chunk) => {
      const text = chunk.toString('utf8');
      logStream.write(text);
      if (settled) return;

      stdoutBuffer += text;
      const lines = stdoutBuffer.split(/\r?\n/);
      stdoutBuffer = lines.pop() || '';

      for (const line of lines) {
        const trimmed = line.trim();
        if (trimmed.startsWith(`${readyPrefix} `)) {
          const jsonPart = trimmed.slice(readyPrefix.length + 1).trim();
          try {
            const ready = JSON.parse(jsonPart);
            settled = true;
            clearTimeout(timer);
            resolve({
              name,
              child,
              ready,
              stop: () => {
                stopChild(child);
                logStream.end();
              }
            });
            return;
          } catch (err) {
            settled = true;
            clearTimeout(timer);
            stopChild(child);
            logStream.end();
            reject(new Error(`${name} emitted invalid READY JSON: ${err.message}`));
            return;
          }
        }
      }
    });

    child.stderr.on('data', (chunk) => {
      const text = chunk.toString('utf8');
      logStream.write(text);
      stderrTail = (stderrTail + text).slice(-2000);
    });

    child.once('error', (err) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      logStream.end();
      reject(err);
    });

    child.once('exit', (code, signal) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      logStream.end();
      reject(new Error(`${name} exited prematurely (code=${code}, signal=${signal})${stderrTail ? `\n${stderrTail}` : ''}`));
    });
  });
}

module.exports = {
  spawnReadyService,
  stopChild
};
