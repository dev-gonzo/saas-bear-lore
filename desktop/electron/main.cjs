const crypto = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const { app, BrowserWindow, ipcMain, Menu, nativeImage, nativeTheme, safeStorage, shell } = require('electron');
const {
  getCoreApiBinary,
  getBffBinary,
  getAiEngineBinary,
  getRepoAiEngineDir,
  getFrontendDistDir,
  getUserDataDirs
} = require('./paths.cjs');
const { PREFERRED_PORTS, allocatePort } = require('./ports.cjs');
const { startPostgres, stopPostgres } = require('./postgres.cjs');
const { spawnReadyService } = require('./processes.cjs');
const { startLanguageTool } = require('./languagetool.cjs');
const {
  readDesktopSettings,
  writeDesktopSettings,
  hasEmbeddedOllama,
  listOllamaModels,
  pullOllamaModel,
  deleteOllamaModel,
  detectHardwareInfo,
  startEmbeddedOllama
} = require('./ollama.cjs');

let mainWindow = null;
let runtimeDirs = null;
let pgHandle = null;
let coreHandle = null;
let aiHandle = null;
let bffHandle = null;
let ollamaHandle = null;
let languageToolHandle = null;
let isShuttingDown = false;

const runtimeState = {
  status: 'starting',
  message: 'Inicializando Bear Lore Desktop...',
  postgres: {
    status: 'stopped',
    host: '127.0.0.1',
    port: null,
    database: null,
    pgDataDir: null,
    error: null
  },
  coreApi: {
    status: 'stopped',
    url: null,
    error: null
  },
  aiEngine: {
    status: 'stopped',
    url: null,
    error: null
  },
  bff: {
    status: 'stopped',
    url: null,
    error: null
  },
  ollama: {
    enabled: true,
    available: false,
    status: 'stopped',
    url: null,
    error: null
  },
  reviewer: {
    status: 'stopped',
    url: null,
    error: null
  }
};

function broadcastStatus() {
  if (mainWindow && !mainWindow.isDestroyed()) {
    mainWindow.webContents.send('bearLore:runtime:status-changed', runtimeState);
  }
}

function decryptApiKey(encryptedBase64) {
  if (!encryptedBase64) return '';
  try {
    if (safeStorage.isEncryptionAvailable()) {
      return safeStorage.decryptString(Buffer.from(encryptedBase64, 'base64'));
    }
    return Buffer.from(encryptedBase64, 'base64').toString('utf8');
  } catch {
    return '';
  }
}

function encryptApiKey(plainText) {
  const clean = String(plainText || '').trim();
  if (!clean) return '';
  if (safeStorage.isEncryptionAvailable()) {
    return safeStorage.encryptString(clean).toString('base64');
  }
  return Buffer.from(clean, 'utf8').toString('base64');
}

function buildPublicSettings(settings) {
  const providerSettings = new Map((settings.externalProviders || []).map((item) => [item.provider, item]));
  return {
    theme: settings.theme,
    ollamaEnabled: settings.ollamaEnabled,
    models: settings.models,
    processes: settings.processes,
    processModels: settings.processModels,
    external: {
      provider: settings.external.provider,
      baseUrl: settings.external.baseUrl,
      model: settings.external.model,
      embeddingModel: settings.external.embeddingModel,
      hasApiKey: Boolean(settings.external.apiKeyEncrypted)
    },
    externalModels: (settings.externalModels || []).map((item) => ({
      id: item.id,
      provider: item.provider,
      baseUrl: item.baseUrl,
      model: item.model,
      hasApiKey: Boolean(providerSettings.get(item.provider)?.apiKeyEncrypted || (settings.external.provider === item.provider && settings.external.apiKeyEncrypted))
    })),
    externalProviders: (settings.externalProviders || []).map((provider) => ({
      provider: provider.provider,
      baseUrl: provider.baseUrl,
      hasApiKey: Boolean(provider.apiKeyEncrypted),
      models: (settings.externalModels || [])
        .filter((item) => item.provider === provider.provider)
        .map(({ id, model }) => ({ id, provider: provider.provider, baseUrl: provider.baseUrl, model }))
    })),
    dataDir: runtimeDirs?.root || '',
    hardware: runtimeDirs ? detectHardwareInfo(runtimeDirs) : null
  };
}

function getSettingsConfigDir() {
  return runtimeDirs?.config || path.join(app.getPath('userData'), 'config');
}

function applyWindowTheme(theme) {
  const mode = theme === 'light' ? 'light' : 'dark';
  nativeTheme.themeSource = mode;
  if (mainWindow && !mainWindow.isDestroyed()) {
    const color = mode === 'light' ? '#f7f7fb' : '#0c0c18';
    mainWindow.setBackgroundColor(mode === 'light' ? '#f7f7fb' : '#111318');
    mainWindow.setTitleBarOverlay({ color, symbolColor: mode === 'light' ? '#252537' : '#e6e9ef', height: 32 });
  }
}

function resolveExternalForProcess(settings, procKey) {
  const sel = String(settings.processModels?.[procKey] || '');
  if (!sel.startsWith('external:')) return null;
  const id = sel.slice('external:'.length);
  return (settings.externalModels || []).find((m) => m.id === id) || null;
}

async function syncAiEngineConfig() {
  if (!aiHandle?.ready?.url || !runtimeDirs) return;
  const settings = readDesktopSettings(runtimeDirs.config);
  const llmEntry =
    resolveExternalForProcess(settings, 'contextualization') ||
    resolveExternalForProcess(settings, 'chat') ||
    resolveExternalForProcess(settings, 'review');
  const embedEntry = resolveExternalForProcess(settings, 'embeddings');
  const activeExt = llmEntry || embedEntry;
  const providerKey = (provider) => {
    const providerSettings = settings.externalProviders?.find((item) => item.provider === provider);
    const legacyKey = settings.external.provider === provider ? settings.external.apiKeyEncrypted : '';
    return decryptApiKey(providerSettings?.apiKeyEncrypted || legacyKey);
  };
  const apiKey = providerKey(activeExt?.provider || settings.external.provider);
  const externalModels = (settings.externalModels || []).map((item) => ({
    id: item.id,
    provider: item.provider,
    baseUrl: item.baseUrl,
    model: item.model,
    apiKey: providerKey(item.provider)
  }));
  await fetch(`${aiHandle.ready.url}/internal/runtime/config`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      ollamaEnabled: settings.ollamaEnabled,
      ollamaUrl: runtimeState.ollama.url || '',
      models: settings.models,
      processes: settings.processes,
      processModels: settings.processModels,
      externalModels,
      external: {
        provider: activeExt?.provider || settings.external.provider,
        baseUrl: activeExt?.baseUrl || settings.external.baseUrl,
        model: llmEntry?.model || settings.external.model,
        embeddingModel: embedEntry?.model || settings.external.embeddingModel,
        apiKey
      }
    })
  }).catch(() => {});
}

function getOrCreateSystemKey(configDir) {
  const keyPath = path.join(configDir, 'system.key');
  if (fs.existsSync(keyPath)) {
    const existing = fs.readFileSync(keyPath, 'utf8').trim();
    if (existing.length >= 32) return existing;
  }
  const generated = crypto.randomBytes(32).toString('hex');
  fs.writeFileSync(keyPath, generated, { encoding: 'utf8', mode: 0o600 });
  return generated;
}

function createWindow() {
  const settings = readDesktopSettings(getSettingsConfigDir());
  const mode = settings.theme === 'light' ? 'light' : 'dark';
  nativeTheme.themeSource = mode;
  mainWindow = new BrowserWindow({
    width: 1280,
    height: 820,
    minWidth: 960,
    minHeight: 640,
    icon: nativeImage.createFromPath(path.join(__dirname, 'icon.png')),
    titleBarStyle: 'hidden',
    titleBarOverlay: { color: mode === 'light' ? '#f7f7fb' : '#0c0c18', symbolColor: mode === 'light' ? '#252537' : '#e6e9ef', height: 32 },
    backgroundColor: mode === 'light' ? '#f7f7fb' : '#111318',
    autoHideMenuBar: true,
    webPreferences: {
      preload: path.join(__dirname, 'preload.cjs'),
      contextIsolation: true,
      nodeIntegration: false
    }
  });

  mainWindow.setMenuBarVisibility(false);
  mainWindow.loadFile(path.join(__dirname, 'splash.html'));
  mainWindow.on('closed', () => {
    mainWindow = null;
  });
}

async function setOllamaEnabled(enabled, settingsOverride = null) {
  if (!runtimeDirs) return runtimeState.ollama;
  const current = settingsOverride || readDesktopSettings(runtimeDirs.config);
  const updated = writeDesktopSettings(runtimeDirs.config, { ...current, ollamaEnabled: enabled });
  runtimeState.ollama.enabled = enabled;
  runtimeState.ollama.available = hasEmbeddedOllama();

  if (!enabled) {
    if (ollamaHandle) {
      try { ollamaHandle.stop(); } catch {}
      ollamaHandle = null;
    }
    runtimeState.ollama.status = 'disabled';
    runtimeState.ollama.url = null;
    runtimeState.ollama.error = null;
    broadcastStatus();
    await syncAiEngineConfig();
    return runtimeState.ollama;
  }

  if (!runtimeState.ollama.available) {
    runtimeState.ollama.status = 'unavailable';
    runtimeState.ollama.error = 'Binário do Ollama embutido não encontrado.';
    broadcastStatus();
    await syncAiEngineConfig();
    return runtimeState.ollama;
  }

  if (!ollamaHandle) {
    runtimeState.ollama.status = 'starting';
    runtimeState.ollama.error = null;
    broadcastStatus();
    try {
      const ollamaPort = await allocatePort(PREFERRED_PORTS.ollama);
      ollamaHandle = await startEmbeddedOllama({
        dirs: runtimeDirs,
        port: ollamaPort,
        settings: updated,
        onProgress: (msg) => {
          runtimeState.message = msg;
          broadcastStatus();
        }
      });
      runtimeState.ollama.status = 'running';
      runtimeState.ollama.url = ollamaHandle.url;
    } catch (err) {
      runtimeState.ollama.status = 'error';
      runtimeState.ollama.error = err instanceof Error ? err.message : String(err);
    }
  }

  broadcastStatus();
  await syncAiEngineConfig();
  return runtimeState.ollama;
}

function registerIpc() {
  ipcMain.handle('bearLore:ping', () => 'pong');
  ipcMain.handle('bearLore:runtime:get-status', () => JSON.parse(JSON.stringify(runtimeState)));
  ipcMain.handle('bearLore:ollama:get-status', () => ({ ...runtimeState.ollama }));
  ipcMain.handle('bearLore:ollama:set-enabled', (_event, enabled) => setOllamaEnabled(Boolean(enabled)));

  ipcMain.handle('bearLore:ollama:list-models', async () => {
    if (!runtimeState.ollama.url) return [];
    return listOllamaModels(runtimeState.ollama.url);
  });

  ipcMain.handle('bearLore:ollama:pull-model', async (_event, modelName) => {
    if (!runtimeState.ollama.url) {
      throw new Error('Ollama local não está ativo.');
    }
    const name = String(modelName || '').trim();
    if (!name) throw new Error('Informe o nome do modelo.');
    await pullOllamaModel(runtimeState.ollama.url, name, ollamaHandle?.logStream, (evt) => {
      if (mainWindow && !mainWindow.isDestroyed()) {
        mainWindow.webContents.send('bearLore:ollama:pull-progress', evt);
      }
    });
    return listOllamaModels(runtimeState.ollama.url);
  });

  ipcMain.handle('bearLore:ollama:delete-model', async (_event, modelName) => {
    if (!runtimeState.ollama.url) {
      throw new Error('Ollama local não está ativo.');
    }
    await deleteOllamaModel(runtimeState.ollama.url, String(modelName || '').trim());
    return listOllamaModels(runtimeState.ollama.url);
  });

  ipcMain.handle('bearLore:settings:get', () => {
    const settings = readDesktopSettings(getSettingsConfigDir());
    return buildPublicSettings(settings);
  });

  ipcMain.handle('bearLore:settings:update', async (_event, patch) => {
    if (!runtimeDirs) {
      throw new Error('O runtime desktop ainda está inicializando. Tente salvar novamente em instantes.');
    }
    const current = readDesktopSettings(runtimeDirs.config);
    const nextExternal = { ...current.external };
    if (patch?.external) {
      if (typeof patch.external.provider === 'string') nextExternal.provider = patch.external.provider;
      if (typeof patch.external.baseUrl === 'string') nextExternal.baseUrl = patch.external.baseUrl;
      if (typeof patch.external.model === 'string') nextExternal.model = patch.external.model;
      if (typeof patch.external.embeddingModel === 'string') nextExternal.embeddingModel = patch.external.embeddingModel;
      if (typeof patch.external.apiKey === 'string') {
        nextExternal.apiKeyEncrypted = encryptApiKey(patch.external.apiKey);
      }
      if (patch.external.clearApiKey) {
        nextExternal.apiKeyEncrypted = '';
      }
    }

    let nextExternalModels = current.externalModels || [];
    if (Array.isArray(patch?.externalModels)) {
      const existingById = new Map(nextExternalModels.map((item) => [item.id, item]));
      nextExternalModels = patch.externalModels
        .filter((item) => item && typeof item === 'object' && String(item.model || '').trim())
        .map((item, idx) => {
          const id = String(item.id || `ext-${Date.now()}-${idx}`).trim();
          const prev = existingById.get(id);
          let apiKeyEncrypted = prev?.apiKeyEncrypted || '';
          if (typeof item.apiKey === 'string' && item.apiKey.trim()) {
            apiKeyEncrypted = encryptApiKey(item.apiKey.trim());
          } else if (item.clearApiKey) {
            apiKeyEncrypted = '';
          }
          return {
            id,
            provider: String(item.provider || prev?.provider || 'openrouter'),
            baseUrl: String(item.baseUrl || ''),
            model: String(item.model).trim(),
            apiKeyEncrypted
          };
        });
    }

    let nextExternalProviders = current.externalProviders || [];
    if (Array.isArray(patch?.externalProviders)) {
      const existingByProvider = new Map(nextExternalProviders.map((item) => [item.provider, item]));
      nextExternalProviders = patch.externalProviders
        .filter((item) => item && typeof item === 'object' && ['anthropic', 'gemini', 'openai', 'openrouter', 'openai-compatible'].includes(String(item.provider)))
        .map((item) => {
          const provider = String(item.provider);
          const previous = existingByProvider.get(provider);
          let apiKeyEncrypted = previous?.apiKeyEncrypted || '';
          if (typeof item.apiKey === 'string' && item.apiKey.trim()) apiKeyEncrypted = encryptApiKey(item.apiKey.trim());
          if (item.clearApiKey) apiKeyEncrypted = '';
          return { provider, baseUrl: String(item.baseUrl || previous?.baseUrl || ''), apiKeyEncrypted };
        });
      nextExternal.apiKeyEncrypted = '';
      nextExternalModels = nextExternalModels.map((item) => ({ ...item, apiKeyEncrypted: '' }));
    }

    writeDesktopSettings(runtimeDirs.config, {
      ...current,
      ollamaEnabled: typeof patch?.ollamaEnabled === 'boolean' ? patch.ollamaEnabled : current.ollamaEnabled,
      models: { ...current.models, ...(patch?.models || {}) },
      processes: { ...current.processes, ...(patch?.processes || {}) },
      processModels: { ...(current.processModels || {}), ...(patch?.processModels || {}) },
      external: nextExternal,
      externalModels: nextExternalModels,
      externalProviders: nextExternalProviders
    });
    const persisted = readDesktopSettings(runtimeDirs.config);
    for (const [key, value] of Object.entries(patch?.models || {})) {
      if (persisted.models[key] !== String(value)) throw new Error('Não foi possível confirmar a gravação dos modelos locais.');
    }
    for (const [key, value] of Object.entries(patch?.processes || {})) {
      if (persisted.processes[key] !== value) throw new Error('Não foi possível confirmar a gravação das preferências por processo.');
    }
    if (patch?.external) {
      for (const key of ['provider', 'baseUrl', 'model', 'embeddingModel']) {
        if (typeof patch.external[key] === 'string' && persisted.external[key] !== patch.external[key]) {
          throw new Error('Não foi possível confirmar a gravação do provedor externo.');
        }
      }
      if (typeof patch.external.apiKey === 'string' && patch.external.apiKey.trim() && !persisted.external.apiKeyEncrypted) {
        throw new Error('Não foi possível salvar a chave do provedor externo.');
      }
      if (patch.external.clearApiKey && persisted.external.apiKeyEncrypted) {
        throw new Error('Não foi possível remover a chave do provedor externo.');
      }
    }
    if (Array.isArray(patch?.externalProviders)) {
      for (const item of patch.externalProviders) {
        const stored = persisted.externalProviders.find((provider) => provider.provider === item.provider);
        if (!stored || (item.apiKey && !stored.apiKeyEncrypted) || (item.clearApiKey && stored.apiKeyEncrypted)) {
          throw new Error('Não foi possível confirmar a gravação do provedor externo.');
        }
      }
    }

    if (typeof patch?.ollamaEnabled === 'boolean' && patch.ollamaEnabled !== (ollamaHandle !== null)) {
      await setOllamaEnabled(patch.ollamaEnabled, persisted);
    } else {
      await syncAiEngineConfig();
    }

    return buildPublicSettings(persisted);
  });

  ipcMain.handle('bearLore:settings:open-data-dir', async () => {
    if (runtimeDirs?.root) {
      await shell.openPath(runtimeDirs.root);
    }
  });

  ipcMain.on('bearLore:window:minimize', () => mainWindow?.minimize());
  ipcMain.on('bearLore:window:toggle-maximize', () => {
    if (!mainWindow) return;
    if (mainWindow.isMaximized()) mainWindow.unmaximize();
    else mainWindow.maximize();
  });
  ipcMain.on('bearLore:window:close', () => mainWindow?.close());
  ipcMain.on('bearLore:window:set-theme', (_event, theme) => {
    const mode = theme === 'light' ? 'light' : 'dark';
    const current = readDesktopSettings(getSettingsConfigDir());
    writeDesktopSettings(getSettingsConfigDir(), { ...current, theme: mode });
    applyWindowTheme(mode);
  });
}

function resolveAiEngineLaunch() {
  const bundled = getAiEngineBinary();
  if (fs.existsSync(bundled)) {
    return { executable: bundled, args: [] };
  }
  const repoAiDir = getRepoAiEngineDir();
  const venvPython = path.join(repoAiDir, '.venv', process.platform === 'win32' ? 'Scripts' : 'bin', process.platform === 'win32' ? 'python.exe' : 'python');
  const pythonExe = fs.existsSync(venvPython) ? venvPython : 'python';
  return {
    executable: pythonExe,
    args: [path.join(repoAiDir, 'run_desktop.py')],
    cwd: repoAiDir
  };
}

async function bootstrapRuntime() {
  try {
    runtimeDirs = getUserDataDirs(app.getPath('userData'));
    const settings = readDesktopSettings(runtimeDirs.config);
    const systemKey = getOrCreateSystemKey(runtimeDirs.config);

    runtimeState.ollama.enabled = settings.ollamaEnabled;
    runtimeState.ollama.available = hasEmbeddedOllama();

    runtimeState.message = 'Iniciando banco de dados...';
    broadcastStatus();
    const pgPort = await allocatePort(PREFERRED_PORTS.postgres);
    runtimeState.postgres.status = 'starting';
    runtimeState.postgres.port = pgPort;
    broadcastStatus();

    pgHandle = startPostgres({ dirs: runtimeDirs, port: pgPort });
    runtimeState.postgres = {
      status: 'running',
      host: pgHandle.host,
      port: pgHandle.port,
      database: pgHandle.database,
      pgDataDir: pgHandle.pgDataDir,
      error: null
    };

    if (settings.ollamaEnabled && runtimeState.ollama.available) {
      runtimeState.message = 'Iniciando recursos...';
      broadcastStatus();
      await setOllamaEnabled(true, settings);
    } else {
      runtimeState.ollama.status = settings.ollamaEnabled ? 'unavailable' : 'disabled';
    }

    const corePort = await allocatePort(PREFERRED_PORTS.coreApi);
    const aiPort = await allocatePort(PREFERRED_PORTS.aiEngine);
    const corePlannedUrl = `http://127.0.0.1:${corePort}`;
    const aiPlannedUrl = `http://127.0.0.1:${aiPort}`;

    runtimeState.message = 'Carregando motor de IA...';
    runtimeState.aiEngine.status = 'starting';
    broadcastStatus();

    const aiLaunch = resolveAiEngineLaunch();
    aiHandle = await spawnReadyService({
      name: 'ai-engine',
      executable: aiLaunch.executable,
      args: aiLaunch.args,
      logFile: path.join(runtimeDirs.logs, 'ai-engine.log'),
      readyPrefix: 'BEAR_LORE_AI_READY',
      env: {
        PYTHONPATH: aiLaunch.cwd || '',
        AI_ENGINE_PORT: String(aiPort),
        AI_ENGINE_MODE: 'mock',
        AI_ENGINE_OLLAMA_URL: runtimeState.ollama.url || 'http://127.0.0.1:11434',
        WORKER_CORE_CALLBACK_URL: corePlannedUrl,
        CONTEXTUALIZATION_SYSTEM_KEY: systemKey
      }
    });
    runtimeState.aiEngine = { status: 'running', url: aiHandle.ready.url, error: null };
    await syncAiEngineConfig();

    runtimeState.message = 'Iniciando revisor ortográfico local...';
    runtimeState.reviewer.status = 'starting';
    broadcastStatus();
    try {
      const reviewerPort = await allocatePort(PREFERRED_PORTS.languageTool);
      languageToolHandle = await startLanguageTool({
        port: reviewerPort,
        logFile: path.join(runtimeDirs.logs, 'reviewer.log')
      });
      runtimeState.reviewer = { status: 'running', url: languageToolHandle.url, error: null };
    } catch (err) {
      runtimeState.reviewer = {
        status: 'error',
        url: null,
        error: err instanceof Error ? err.message : String(err)
      };
    }

    runtimeState.message = 'Carregando serviços e banco de dados...';
    runtimeState.coreApi.status = 'starting';
    broadcastStatus();

    coreHandle = await spawnReadyService({
      name: 'core-api',
      executable: getCoreApiBinary(),
      logFile: path.join(runtimeDirs.logs, 'core-api.log'),
      readyPrefix: 'BEAR_LORE_CORE_READY',
      env: {
        CORE_API_PORT: String(corePort),
        CORE_API_DATABASE_URL: pgHandle.databaseUrl,
        CORE_API_LOCAL_STORAGE_DIR: runtimeDirs.artifacts,
        AI_ENGINE_URL: aiHandle.ready.url || aiPlannedUrl,
        CORE_API_AI_ENGINE_URL: aiHandle.ready.url || aiPlannedUrl,
        LANGUAGETOOL_URL: runtimeState.reviewer.url || '',
        CONTEXTUALIZATION_SYSTEM_KEY: systemKey,
        BEAR_LORE_LOG_LEVEL: 'info'
      }
    });
    runtimeState.coreApi = { status: 'running', url: coreHandle.ready.url, error: null };

    runtimeState.message = 'Iniciando interface...';
    runtimeState.bff.status = 'starting';
    broadcastStatus();

    const bffPort = await allocatePort(PREFERRED_PORTS.bff);
    bffHandle = await spawnReadyService({
      name: 'bff',
      executable: getBffBinary(),
      logFile: path.join(runtimeDirs.logs, 'bff.log'),
      readyPrefix: 'BEAR_LORE_BFF_READY',
      env: {
        BFF_PORT: String(bffPort),
        BFF_CORE_API_URL: coreHandle.ready.url,
        BFF_AI_ENGINE_URL: aiHandle.ready.url,
        BFF_FRONTEND_DIR: getFrontendDistDir(),
        BFF_STATE_DIR: runtimeDirs.config,
        BEAR_LORE_LOG_LEVEL: 'info'
      }
    });
    runtimeState.bff = { status: 'running', url: bffHandle.ready.url, error: null };
    runtimeState.status = 'ready';
    runtimeState.message = 'Bear Lore pronto';
    broadcastStatus();

    if (mainWindow && !mainWindow.isDestroyed()) {
      await mainWindow.loadURL(bffHandle.ready.url);
    }
  } catch (err) {
    runtimeState.status = 'error';
    runtimeState.message = err instanceof Error ? err.message : String(err);
    broadcastStatus();
  }
}

function shutdownServices() {
  if (isShuttingDown) return;
  isShuttingDown = true;

  if (bffHandle) {
    try { bffHandle.stop(); } catch {}
    bffHandle = null;
  }
  if (aiHandle) {
    try { aiHandle.stop(); } catch {}
    aiHandle = null;
  }
  if (ollamaHandle) {
    try { ollamaHandle.stop(); } catch {}
    ollamaHandle = null;
  }
  if (languageToolHandle) {
    try { languageToolHandle.stop(); } catch {}
    languageToolHandle = null;
  }
  if (coreHandle) {
    try { coreHandle.stop(); } catch {}
    coreHandle = null;
  }
  if (pgHandle) {
    try { stopPostgres(pgHandle.pgDataDir); } catch {}
    pgHandle = null;
  }
}

if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  app.on('second-instance', () => {
    if (mainWindow) {
      if (mainWindow.isMinimized()) mainWindow.restore();
      mainWindow.focus();
    }
  });

  app.whenReady().then(() => {
  if (process.platform === 'win32') app.setAppUserModelId('com.bearlore.desktop');
    Menu.setApplicationMenu(null);
    registerIpc();
    createWindow();
    void bootstrapRuntime();
  });

  app.on('before-quit', () => {
    shutdownServices();
  });

  app.on('window-all-closed', () => {
    if (process.platform !== 'darwin') {
      app.quit();
    }
  });
}
