const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { spawn } = require('node:child_process');
const { getOllamaBinary } = require('./paths.cjs');
const { stopChild } = require('./processes.cjs');

const SETTINGS_FILENAME = 'settings.json';
const DEFAULT_SETTINGS = {
  theme: 'light',
  ollamaEnabled: true,
  models: {
    context: 'qwen3:4b-instruct-2507-q4_K_M',
    chat: 'qwen2.5:1.5b',
    embedding: 'nomic-embed-text:v1.5'
  },
  processes: {
    contextualization: 'local',
    chat: 'local',
    embeddings: 'local',
    review: 'local'
  },
  external: {
    provider: 'openrouter',
    baseUrl: 'https://openrouter.ai/api/v1',
    model: 'meta/muse-ember-1.1:free',
    embeddingModel: 'openai/text-embedding-3-small',
    apiKeyEncrypted: ''
  },
  externalModels: [],
  externalProviders: [],
  processModels: {
    contextualization: '',
    chat: '',
    embeddings: '',
    review: ''
  }
};

function normalizeExternalProvider(value) {
  return ['anthropic', 'gemini', 'openai', 'openrouter', 'openai-compatible'].includes(String(value))
    ? String(value)
    : DEFAULT_SETTINGS.external.provider;
}

function normalizeExternalModels(rawList, fallbackExternal) {
  if (Array.isArray(rawList)) {
    return rawList
      .filter((item) => item && typeof item === 'object' && String(item.model || '').trim())
      .map((item, idx) => ({
        id: String(item.id || `ext-${idx + 1}`).trim(),
        provider: normalizeExternalProvider(item.provider),
        baseUrl: String(item.baseUrl || '').trim(),
        model: String(item.model).trim(),
        apiKeyEncrypted: String(item.apiKeyEncrypted || '')
      }));
  }
  const seeded = [];
  if (fallbackExternal?.model) {
    seeded.push({
      id: 'ext-default-chat',
      provider: fallbackExternal.provider,
      baseUrl: fallbackExternal.baseUrl,
      model: fallbackExternal.model,
      apiKeyEncrypted: fallbackExternal.apiKeyEncrypted || ''
    });
  }
  if (fallbackExternal?.embeddingModel && fallbackExternal.embeddingModel !== fallbackExternal.model) {
    seeded.push({
      id: 'ext-default-embed',
      provider: fallbackExternal.provider,
      baseUrl: fallbackExternal.baseUrl,
      model: fallbackExternal.embeddingModel,
      apiKeyEncrypted: fallbackExternal.apiKeyEncrypted || ''
    });
  }
  return seeded;
}

function normalizeExternalProviders(rawProviders, external, models) {
  const providers = new Map();
  const add = (provider, baseUrl, apiKeyEncrypted) => {
    const name = normalizeExternalProvider(provider);
    const current = providers.get(name) || { provider: name, baseUrl: '', apiKeyEncrypted: '' };
    providers.set(name, {
      provider: name,
      baseUrl: String(baseUrl || current.baseUrl || ''),
      apiKeyEncrypted: String(apiKeyEncrypted || current.apiKeyEncrypted || '')
    });
  };
  if (Array.isArray(rawProviders)) {
    for (const item of rawProviders) {
      if (item && typeof item === 'object') add(item.provider, item.baseUrl, item.apiKeyEncrypted);
    }
  }
  for (const item of models) add(item.provider, item.baseUrl, item.apiKeyEncrypted);
  if (external?.apiKeyEncrypted) {
    add(external.provider, external.baseUrl, external.apiKeyEncrypted);
  }
  return [...providers.values()];
}

function mergeSettings(raw) {
  const src = raw && typeof raw === 'object' ? raw : {};
  const external = {
    provider: normalizeExternalProvider(src.external?.provider),
    baseUrl: String(src.external?.baseUrl || DEFAULT_SETTINGS.external.baseUrl),
    model: String(src.external?.model || DEFAULT_SETTINGS.external.model),
    embeddingModel: String(src.external?.embeddingModel || DEFAULT_SETTINGS.external.embeddingModel),
    apiKeyEncrypted: String(src.external?.apiKeyEncrypted || '')
  };
  const externalModels = Array.isArray(src.externalModels)
    ? normalizeExternalModels(src.externalModels, external)
    : Object.keys(src).length > 0 ? normalizeExternalModels(undefined, external) : [];
  return {
    theme: src.theme === 'dark' ? 'dark' : 'light',
    ollamaEnabled: typeof src.ollamaEnabled === 'boolean' ? src.ollamaEnabled : DEFAULT_SETTINGS.ollamaEnabled,
    models: {
      context: String(src.models?.context || DEFAULT_SETTINGS.models.context),
      chat: String(src.models?.chat || DEFAULT_SETTINGS.models.chat),
      embedding: String(src.models?.embedding || DEFAULT_SETTINGS.models.embedding)
    },
    processes: {
      contextualization: normalizeProcessMode(src.processes?.contextualization, DEFAULT_SETTINGS.processes.contextualization),
      chat: normalizeProcessMode(src.processes?.chat, DEFAULT_SETTINGS.processes.chat),
      embeddings: normalizeProcessMode(src.processes?.embeddings, DEFAULT_SETTINGS.processes.embeddings),
      review: normalizeProcessMode(src.processes?.review, DEFAULT_SETTINGS.processes.review)
    },
    external,
    externalModels,
    externalProviders: normalizeExternalProviders(src.externalProviders, Object.keys(src).length > 0 ? external : null, externalModels),
    processModels: {
      contextualization: String(src.processModels?.contextualization || ''),
      chat: String(src.processModels?.chat || ''),
      embeddings: String(src.processModels?.embeddings || ''),
      review: String(src.processModels?.review || '')
    }
  };
}

function normalizeProcessMode(value, fallback) {
  return value === 'local' || value === 'external' || value === 'disabled' ? value : fallback;
}

function readDesktopSettings(configDir) {
  const settingsPath = path.join(configDir, SETTINGS_FILENAME);
  if (!fs.existsSync(settingsPath)) {
    return mergeSettings(null);
  }
  try {
    return mergeSettings(JSON.parse(fs.readFileSync(settingsPath, 'utf8')));
  } catch {
    return mergeSettings(null);
  }
}

function writeDesktopSettings(configDir, next) {
  const settingsPath = path.join(configDir, SETTINGS_FILENAME);
  fs.mkdirSync(configDir, { recursive: true });
  const merged = mergeSettings(next);
  const temporaryPath = path.join(configDir, `.settings-${process.pid}-${Date.now()}.tmp`);
  try {
    fs.writeFileSync(temporaryPath, JSON.stringify(merged, null, 2), { encoding: 'utf8', flag: 'wx' });
    fs.renameSync(temporaryPath, settingsPath);
  } catch (error) {
    try { fs.rmSync(temporaryPath, { force: true }); } catch {}
    throw error;
  }
  return merged;
}

function httpGetOK(url) {
  return new Promise((resolve) => {
    const req = http.get(url, { timeout: 1500 }, (res) => {
      res.resume();
      resolve(res.statusCode >= 200 && res.statusCode < 500);
    });
    req.on('timeout', () => {
      req.destroy();
      resolve(false);
    });
    req.on('error', () => resolve(false));
  });
}

async function waitForOllama(url, timeoutMs = 20000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (await httpGetOK(`${url}/api/tags`)) {
      return;
    }
    await new Promise((r) => setTimeout(r, 350));
  }
  throw new Error(`Embedded Ollama did not become ready at ${url} within ${timeoutMs}ms`);
}

function hasEmbeddedOllama() {
  return fs.existsSync(getOllamaBinary());
}

async function listOllamaModels(url) {
  if (!url) return [];
  try {
    const res = await fetch(`${url}/api/tags`);
    if (!res.ok) return [];
    const data = await res.json();
    return Array.isArray(data.models) ? data.models : [];
  } catch {
    return [];
  }
}

async function pullOllamaModel(url, model, logStream, onProgress) {
  if (logStream) logStream.write(`[bear-lore] pulling Ollama model: ${model}\n`);
  if (onProgress) onProgress({ model, status: 'starting', percent: 0, message: `Baixando modelo ${model}...` });

  const pullRes = await fetch(`${url}/api/pull`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name: model, stream: true })
  });
  if (!pullRes.ok || !pullRes.body) {
    throw new Error(`Falha ao baixar modelo ${model}: HTTP ${pullRes.status}`);
  }

  const reader = pullRes.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  let lastPercent = -1;

  while (true) {
    const { value, done } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    const lines = buffer.split('\n');
    buffer = lines.pop() || '';
    for (const line of lines) {
      const trimmed = line.trim();
      if (!trimmed) continue;
      let evt;
      try {
        evt = JSON.parse(trimmed);
      } catch {
        continue;
      }
      if (evt.error) {
        throw new Error(`Erro ao baixar ${model}: ${evt.error}`);
      }
      if (evt.total > 0 && typeof evt.completed === 'number') {
        const pct = Math.min(100, Math.floor((evt.completed / evt.total) * 100));
        if (pct !== lastPercent) {
          lastPercent = pct;
          if (onProgress) {
            onProgress({ model, status: evt.status || 'downloading', percent: pct, message: `Baixando modelo ${model} (${pct}%)...` });
          }
        }
      } else if (evt.status && onProgress && lastPercent === -1) {
        onProgress({ model, status: evt.status, percent: 0, message: `Preparando modelo ${model} (${evt.status})...` });
      }
    }
  }

  if (logStream) logStream.write(`[bear-lore] model ready: ${model}\n`);
  if (onProgress) onProgress({ model, status: 'success', percent: 100, message: `Modelo ${model} pronto.` });
}

async function deleteOllamaModel(url, model) {
  const res = await fetch(`${url}/api/delete`, {
    method: 'DELETE',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name: model })
  });
  if (!res.ok) {
    throw new Error(`Falha ao remover modelo ${model}: HTTP ${res.status}`);
  }
}

async function ensureConfiguredModels(url, settings, logStream, onProgress) {
  const required = [];
  if (settings.processes.embeddings === 'local' && settings.models.embedding) {
    required.push(settings.models.embedding);
  }
  if (settings.processes.chat === 'local' && settings.models.chat) {
    required.push(settings.models.chat);
  }
  if ((settings.processes.contextualization === 'local' || settings.processes.review === 'local') && settings.models.context) {
    required.push(settings.models.context);
  }

  const uniqueModels = [...new Set(required)];
  if (uniqueModels.length === 0) return;

  const installedModels = await listOllamaModels(url);
  const installedNames = new Set(installedModels.map((m) => m.name));

  for (const model of uniqueModels) {
    if (installedNames.has(model)) continue;
    await pullOllamaModel(url, model, logStream, (evt) => {
      if (onProgress) onProgress(evt.message);
    });
  }
}

function detectHardwareInfo(dirs) {
  const cpuModel = os.cpus()[0]?.model || 'CPU';
  const totalRamGb = Math.round((os.totalmem() / (1024 ** 3)) * 10) / 10;
  let gpuName = null;
  let gpuVram = null;

  try {
    const logPath = path.join(dirs.logs, 'ollama.log');
    if (fs.existsSync(logPath)) {
      const content = fs.readFileSync(logPath, 'utf8');
      const matches = [...content.matchAll(/msg="inference compute"[^\r\n]*name="([^"]+)"[^\r\n]*total="([^"]+)"/g)];
      if (matches.length > 0) {
        const last = matches[matches.length - 1];
        gpuName = last[1];
        gpuVram = last[2];
      }
    }
  } catch {
    // Ignore log read errors
  }

  return { cpuModel, totalRamGb, gpuName, gpuVram };
}

async function startEmbeddedOllama({ dirs, port, settings, onProgress }) {
  const executable = getOllamaBinary();
  if (!fs.existsSync(executable)) {
    throw new Error(`Embedded Ollama binary not found at ${executable}. Run "npm run sync:ollama".`);
  }

  const url = `http://127.0.0.1:${port}`;
  const logStream = fs.createWriteStream(path.join(dirs.logs, 'ollama.log'), { flags: 'a' });
  const child = spawn(executable, ['serve'], {
    shell: false,
    windowsHide: true,
    stdio: ['ignore', 'pipe', 'pipe'],
    env: {
      ...process.env,
      OLLAMA_HOST: `127.0.0.1:${port}`,
      OLLAMA_MODELS: dirs.ollamaModels,
      OLLAMA_CONTEXT_LENGTH: '8192',
      OLLAMA_NUM_PARALLEL: '1',
      OLLAMA_MAX_LOADED_MODELS: '2',
      OLLAMA_KEEP_ALIVE: '10m'
    }
  });

  child.stdout.on('data', (chunk) => logStream.write(chunk));
  child.stderr.on('data', (chunk) => logStream.write(chunk));

  const earlyExit = new Promise((_, reject) => {
    child.once('error', reject);
    child.once('exit', (code, signal) => {
      reject(new Error(`Embedded Ollama exited early (code=${code}, signal=${signal})`));
    });
  });

  try {
    await Promise.race([waitForOllama(url), earlyExit]);
    if (settings) {
      await ensureConfiguredModels(url, settings, logStream, onProgress);
    }
  } catch (err) {
    stopChild(child);
    logStream.end();
    throw err;
  }

  return {
    url,
    port,
    child,
    logStream,
    stop: () => {
      stopChild(child);
      logStream.end();
    }
  };
}

module.exports = {
  DEFAULT_SETTINGS,
  readDesktopSettings,
  writeDesktopSettings,
  hasEmbeddedOllama,
  listOllamaModels,
  pullOllamaModel,
  deleteOllamaModel,
  detectHardwareInfo,
  startEmbeddedOllama
};
