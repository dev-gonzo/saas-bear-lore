import { ChangeDetectionStrategy, Component, OnDestroy, inject, signal } from '@angular/core';
import { AppStateService } from './app-state.service';

interface OllamaModelInfo {
  name: string;
  size: number;
}

interface ExternalModelEntry {
  id: string;
  provider: string;
  baseUrl: string;
  model: string;
  hasApiKey?: boolean;
}

interface ExternalProviderEntry {
  provider: string;
  baseUrl: string;
  hasApiKey: boolean;
  models: ExternalModelEntry[];
}

interface DesktopSettings {
  ollamaEnabled: boolean;
  models: {
    context: string;
    chat: string;
    embedding: string;
  };
  processes: {
    contextualization: 'local' | 'external' | 'disabled';
    chat: 'local' | 'external' | 'disabled';
    embeddings: 'local' | 'external' | 'disabled';
    review: 'local' | 'external' | 'disabled';
  };
  processModels?: {
    contextualization: string;
    chat: string;
    embeddings: string;
    review: string;
  };
  external: {
    provider: string;
    baseUrl: string;
    model: string;
    embeddingModel: string;
    hasApiKey: boolean;
  };
  externalModels?: ExternalModelEntry[];
  externalProviders?: ExternalProviderEntry[];
  dataDir: string;
  hardware: {
    cpuModel: string;
    totalRamGb: number;
    gpuName: string | null;
    gpuVram: string | null;
  } | null;
}

interface BearLoreBridge {
  settings?: {
    get: () => Promise<DesktopSettings>;
    update: (patch: unknown) => Promise<DesktopSettings>;
    openDataDir: () => Promise<void>;
  };
  ollama?: {
    getStatus: () => Promise<{ enabled: boolean; available: boolean; status: string; url: string | null; error: string | null }>;
    setEnabled: (enabled: boolean) => Promise<{ enabled: boolean; available: boolean; status: string; url: string | null; error: string | null }>;
    listModels: () => Promise<OllamaModelInfo[]>;
    pullModel: (name: string) => Promise<OllamaModelInfo[]>;
    deleteModel: (name: string) => Promise<OllamaModelInfo[]>;
    onPullProgress: (cb: (evt: { model: string; status: string; percent: number; message: string }) => void) => () => void;
  };
}

@Component({
  selector: 'app-settings-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="settings-page-shell">
    <div class="dashboard-heading">
      <div>
        <p class="eyebrow">PREFERÊNCIAS DO APLICATIVO</p>
        <h1>Configurações</h1>
        <p class="home-copy">Gerencie aparência, armazenamento local, modelos de IA e controle por processo.</p>
      </div>
    </div>

    @if (statusMessage()) {
      <div class="settings-toast" [class.is-error]="statusError()" role="status" aria-live="polite">
        <span class="material-symbols-rounded" aria-hidden="true">{{ statusError() ? 'warning' : 'check_circle' }}</span>
        <span>{{ statusMessage() }}</span>
        <button type="button" class="settings-toast-close" aria-label="Fechar aviso" (click)="statusMessage.set('')"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
      </div>
    }

    <div class="settings-tabs" role="tablist">
      <button type="button" role="tab" [class.active]="activeTab() === 'general'" (click)="activeTab.set('general')">Geral</button>
      <button type="button" role="tab" [class.active]="activeTab() === 'ai'" (click)="activeTab.set('ai')">Inteligência Artificial</button>
    </div>

    <div class="settings-tab-content">
    @if (activeTab() === 'general') {
      <div class="settings-stack">
        <article class="dashboard-card">
          <h2>Tema visual</h2>
          <p>Escolha a aparência da interface do Bear Lore.</p>
          <div class="settings-row-actions">
            <button type="button" class="settings-chip" [class.active]="state.theme() === 'dark'" (click)="state.setTheme('dark')">Escuro</button>
            <button type="button" class="settings-chip" [class.active]="state.theme() === 'light'" (click)="state.setTheme('light')">Claro</button>
          </div>
        </article>

        <article class="dashboard-card">
          <h2>Armazenamento local</h2>
          <p>Seus manuscritos, banco PostgreSQL, artefatos e modelos locais ficam salvos no seu computador.</p>
          @if (settings(); as s) {
            <div class="settings-path-row">
              <code>{{ s.dataDir || 'Diretório local do usuário' }}</code>
              <button type="button" class="btn btn-sm btn-outline-secondary" (click)="openDataDir()">Abrir pasta de dados</button>
            </div>
          }
        </article>
      </div>
    } @else {
      <div class="settings-stack">
        @if (settings(); as s) {
          <article class="dashboard-card">
            <h2>Uso de IA por processo</h2>
            <p>Escolha diretamente o modelo local ou externo usado em cada fluxo, ou desative.</p>
            <div class="settings-process-list">
              <div class="settings-process-row">
                <div>
                  <strong>Contextualização de capítulos e obra</strong>
                  <small>Extração de personagens, locais, objetos, eventos e relações.</small>
                </div>
                <select class="form-select" [value]="draftProcessModels().contextualization" (change)="updateProcessSelection('contextualization', $any($event.target).value)">
                  <option value="disabled" [selected]="draftProcessModels().contextualization === 'disabled'">Desativado</option>
                  @if (s.ollamaEnabled && localProcessOptions('contextualization').length > 0) {
                    <optgroup label="IA Local (Ollama)">
                      @for (m of localProcessOptions('contextualization'); track m) {
                        <option [value]="'local:' + m" [selected]="draftProcessModels().contextualization === 'local:' + m">Local: {{ m }}</option>
                      }
                    </optgroup>
                  }
                  @if (externalModels().length > 0) {
                    <optgroup label="Provedores Externos">
                      @for (ext of externalModels(); track ext.id) {
                        <option [value]="'external:' + ext.id" [selected]="draftProcessModels().contextualization === 'external:' + ext.id">{{ providerLabel(ext.provider) }}: {{ ext.model }}</option>
                      }
                    </optgroup>
                  }
                </select>
              </div>

              <div class="settings-process-row">
                <div>
                  <strong>Chat com o manuscrito (Conversar)</strong>
                  <small>Perguntas e respostas sobre o conteúdo e contexto da obra.</small>
                </div>
                <select class="form-select" [value]="draftProcessModels().chat" (change)="updateProcessSelection('chat', $any($event.target).value)">
                  <option value="disabled" [selected]="draftProcessModels().chat === 'disabled'">Desativado</option>
                  @if (s.ollamaEnabled && localProcessOptions('chat').length > 0) {
                    <optgroup label="IA Local (Ollama)">
                      @for (m of localProcessOptions('chat'); track m) {
                        <option [value]="'local:' + m" [selected]="draftProcessModels().chat === 'local:' + m">Local: {{ m }}</option>
                      }
                    </optgroup>
                  }
                  @if (externalModels().length > 0) {
                    <optgroup label="Provedores Externos">
                      @for (ext of externalModels(); track ext.id) {
                        <option [value]="'external:' + ext.id" [selected]="draftProcessModels().chat === 'external:' + ext.id">{{ providerLabel(ext.provider) }}: {{ ext.model }}</option>
                      }
                    </optgroup>
                  }
                </select>
              </div>

              <div class="settings-process-row">
                <div>
                  <strong>Embeddings e busca semântica</strong>
                  <small>Indexação vetorial no PostgreSQL (pgvector) para recuperação de trechos.</small>
                </div>
                <select class="form-select" [value]="draftProcessModels().embeddings" (change)="updateProcessSelection('embeddings', $any($event.target).value)">
                  <option value="disabled" [selected]="draftProcessModels().embeddings === 'disabled'">Desativado</option>
                  @if (s.ollamaEnabled && localProcessOptions('embeddings').length > 0) {
                    <optgroup label="IA Local (Ollama)">
                      @for (m of localProcessOptions('embeddings'); track m) {
                        <option [value]="'local:' + m" [selected]="draftProcessModels().embeddings === 'local:' + m">Local: {{ m }}</option>
                      }
                    </optgroup>
                  }
                  @if (externalModels().length > 0) {
                    <optgroup label="Provedores Externos">
                      @for (ext of externalModels(); track ext.id) {
                        @if (ext.provider !== 'anthropic') {
                          <option [value]="'external:' + ext.id" [selected]="draftProcessModels().embeddings === 'external:' + ext.id">{{ providerLabel(ext.provider) }}: {{ ext.model }}</option>
                        }
                      }
                    </optgroup>
                  }
                </select>
              </div>

              <div class="settings-process-row">
                <div>
                  <strong>Revisão assistida</strong>
                  <small>Sugestões de revisão e análise de estilo com apoio de IA.</small>
                </div>
                <select class="form-select" [value]="draftProcessModels().review" (change)="updateProcessSelection('review', $any($event.target).value)">
                  <option value="disabled" [selected]="draftProcessModels().review === 'disabled'">Desativado</option>
                  @if (s.ollamaEnabled && localProcessOptions('review').length > 0) {
                    <optgroup label="IA Local (Ollama)">
                      @for (m of localProcessOptions('review'); track m) {
                        <option [value]="'local:' + m" [selected]="draftProcessModels().review === 'local:' + m">Local: {{ m }}</option>
                      }
                    </optgroup>
                  }
                  @if (externalModels().length > 0) {
                    <optgroup label="Provedores Externos">
                      @for (ext of externalModels(); track ext.id) {
                        <option [value]="'external:' + ext.id" [selected]="draftProcessModels().review === 'external:' + ext.id">{{ providerLabel(ext.provider) }}: {{ ext.model }}</option>
                      }
                    </optgroup>
                  }
                </select>
              </div>
            </div>
          </article>

          <article class="dashboard-card">
            <div class="settings-card-head">
              <div>
                <h2>IA Local (Ollama embutido)</h2>
                <p>
                  @if (s.hardware?.gpuName) {
                    Hardware detectado: {{ s.hardware?.gpuName }} ({{ s.hardware?.gpuVram }}) • {{ s.hardware?.totalRamGb }} GB RAM
                  } @else if (s.hardware) {
                    Hardware detectado: {{ s.hardware.cpuModel }} • {{ s.hardware.totalRamGb }} GB RAM
                  } @else {
                    Execute modelos localmente sem enviar dados para a nuvem.
                  }
                </p>
              </div>
              <button type="button" class="btn" [class.btn-primary]="s.ollamaEnabled" [class.btn-outline-secondary]="!s.ollamaEnabled" [disabled]="busy()" (click)="toggleOllama(!s.ollamaEnabled)">
                {{ s.ollamaEnabled ? 'Ativado' : 'Desativado' }}
              </button>
            </div>

            @if (s.ollamaEnabled) {
              <div class="settings-models-section">
                <h3>Modelos instalados e download</h3>
                <div class="settings-pull-row">
                  <input class="form-control workspace-name-input" type="text" placeholder="Ex.: qwen3:4b-instruct-2507-q4_K_M ou llama3.2:3b" [value]="pullDraft()" (input)="pullDraft.set($any($event.target).value)" />
                  <button type="button" class="btn btn-primary" [disabled]="pulling() || !pullDraft().trim()" (click)="pullModel(pullDraft())">
                    {{ pulling() ? 'Baixando...' : 'Baixar modelo' }}
                  </button>
                </div>

                @if (pullProgress()) {
                  <p class="settings-notice">{{ pullProgress() }}</p>
                }

                <div class="settings-suggestions">
                  <span>Sugestões:</span>
                  @for (tag of suggestedModels; track tag) {
                    <button type="button" class="settings-chip" [disabled]="pulling()" (click)="pullModel(tag)">+ {{ tag }}</button>
                  }
                </div>

                <div class="settings-installed-list">
                  @for (m of installedModels(); track m.name) {
                    <div class="settings-installed-item">
                      <div>
                        <strong>{{ m.name }}</strong>
                        <small>{{ formatSize(m.size) }}</small>
                      </div>
                      <button type="button" class="btn btn-sm btn-outline-danger" [disabled]="busy()" (click)="deleteModel(m.name)">Remover</button>
                    </div>
                  }
                  @if (installedModels().length === 0) {
                    <p class="settings-empty">Nenhum modelo instalado ainda no Ollama local.</p>
                  }
                </div>
              </div>
            }
          </article>

          <article class="dashboard-card">
            <h2>Provedores Externos (Opcional)</h2>
            <p>Cadastre cada provedor uma vez. A chave fica associada ao provedor e pode ser usada por todos os modelos cadastrados nele.</p>
            <div class="settings-grid-3">
              <label class="settings-field">
                <span>Provedor</span>
                <select class="form-select" [value]="externalProvider()" (change)="changeProvider($any($event.target).value)">
                  <option value="anthropic">Claude IA</option>
                  <option value="gemini">Gemini</option>
                  <option value="openai">ChatGPT (OpenAI)</option>
                  <option value="openrouter">OpenRouter</option>
                  <option value="openai-compatible">Genérico (compatível com OpenAI)</option>
                </select>
              </label>
              @if (externalProvider() === 'openai-compatible') {
                <label class="settings-field">
                  <span>URL Base compatível com OpenAI</span>
                  <input class="form-control workspace-name-input" type="url" [value]="externalBaseUrl()" (input)="externalBaseUrl.set($any($event.target).value)" placeholder="https://api.exemplo.com/v1" />
                </label>
              }
              <label class="settings-field">
                <span>Chave de API {{ selectedProviderHasKey() ? '(salva)' : '' }}</span>
                <input class="form-control workspace-name-input" type="password" [placeholder]="apiKeyPlaceholder()" [value]="externalApiKey()" (input)="externalApiKey.set($any($event.target).value)" />
              </label>
            </div>
            <div class="settings-row-actions">
              <button type="button" class="btn btn-primary" [disabled]="busy() || !validProviderDraft()" (click)="saveExternalProvider()">{{ providerExists() ? 'Salvar provedor' : '+ Adicionar provedor' }}</button>
            </div>
            @if (externalProviders().length > 0) {
              <div class="settings-providers-list">
                @for (provider of externalProviders(); track provider.provider) {
                  <section class="settings-provider-card">
                    <div class="settings-card-head">
                      <div>
                        <h3>{{ providerLabel(provider.provider) }}</h3>
                        <p>{{ provider.baseUrl || 'URL compatível definida pelo usuário' }} · {{ provider.hasApiKey ? 'Chave configurada' : 'Sem chave' }}</p>
                      </div>
                      <button type="button" class="btn btn-sm btn-outline-danger" [disabled]="busy()" (click)="removeExternalProvider(provider.provider)">Remover provedor</button>
                    </div>
                    <div class="settings-pull-row">
                      <input class="form-control workspace-name-input" type="text" [value]="providerModelDrafts()[provider.provider] || ''" (input)="setProviderModelDraft(provider.provider, $any($event.target).value)" placeholder="Nome do modelo remoto" />
                      <button type="button" class="btn btn-primary" [disabled]="busy() || !(providerModelDrafts()[provider.provider] || '').trim()" (click)="addExternalModel(provider.provider)">+ Adicionar modelo</button>
                    </div>
                    <div class="settings-installed-list">
                      @for (model of provider.models; track model.id) {
                        <div class="settings-installed-item">
                          <div><strong>{{ model.model }}</strong></div>
                          <button type="button" class="btn btn-sm btn-outline-danger" [disabled]="busy()" (click)="removeExternalModel(model.id)">Remover</button>
                        </div>
                      }
                      @if (provider.models.length === 0) {
                        <p class="settings-empty">Nenhum modelo cadastrado para este provedor.</p>
                      }
                    </div>
                  </section>
                }
              </div>
            } @else {
              <p class="settings-empty">Nenhum provedor externo cadastrado.</p>
            }
          </article>
        }
      </div>
    }
    </div>
    </div>
  `,
})
export class SettingsPageComponent implements OnDestroy {
  protected readonly state = inject(AppStateService);
  protected readonly activeTab = signal<'general' | 'ai'>('general');
  protected readonly settings = signal<DesktopSettings | null>(null);
  protected readonly draftModels = signal<DesktopSettings['models']>({ context: '', chat: '', embedding: '' });
  protected readonly draftProcesses = signal<DesktopSettings['processes']>({ contextualization: 'local', chat: 'local', embeddings: 'local', review: 'local' });
  protected readonly draftProcessModels = signal<{ contextualization: string; chat: string; embeddings: string; review: string }>({
    contextualization: 'disabled',
    chat: 'disabled',
    embeddings: 'disabled',
    review: 'disabled',
  });
  protected readonly externalModels = signal<ExternalModelEntry[]>([]);
  protected readonly externalProviders = signal<ExternalProviderEntry[]>([]);
  protected readonly providerModelDrafts = signal<Record<string, string>>({});
  protected readonly installedModels = signal<OllamaModelInfo[]>([]);
  protected readonly pullDraft = signal('');
  protected readonly pullProgress = signal('');
  protected readonly statusMessage = signal('');
  protected readonly statusError = signal(false);
  protected readonly pulling = signal(false);
  protected readonly busy = signal(false);

  protected readonly externalProvider = signal('openrouter');
  protected readonly externalBaseUrl = signal('https://openrouter.ai/api/v1');
  protected readonly externalApiKey = signal('');

  protected readonly suggestedModels = [
    'qwen3:4b-instruct-2507-q4_K_M',
    'qwen2.5:1.5b',
    'qwen2.5:3b',
    'nomic-embed-text:v1.5',
    'llama3.2:3b'
  ];

  private readonly unsubscribePull: (() => void) | null = null;

  private get bridge(): BearLoreBridge | undefined {
    return (window as unknown as { bearLore?: BearLoreBridge }).bearLore;
  }

  constructor() {
    void this.loadAll();
    if (this.bridge?.ollama?.onPullProgress) {
      this.unsubscribePull = this.bridge.ollama.onPullProgress((evt) => {
        this.pullProgress.set(evt.message || '');
      });
    }
  }

  ngOnDestroy(): void {
    this.unsubscribePull?.();
  }

  private statusTimer: ReturnType<typeof setTimeout> | null = null;
  private showStatus(message: string, isError = false, autoHideMs = 3500): void {
    if (this.statusTimer) {
      clearTimeout(this.statusTimer);
      this.statusTimer = null;
    }
    this.statusError.set(isError);
    this.statusMessage.set(message);
    if (!isError && autoHideMs > 0) {
      this.statusTimer = setTimeout(() => {
        this.statusMessage.set('');
        this.statusTimer = null;
      }, autoHideMs);
    }
  }

  private resolveProcessSelection(loaded: DesktopSettings, proc: 'contextualization' | 'chat' | 'embeddings' | 'review'): string {
    const explicit = loaded.processModels?.[proc];
    if (explicit) return explicit;
    const mode = loaded.processes[proc];
    if (mode === 'disabled') return 'disabled';
    if (mode === 'external') {
      const list = loaded.externalModels || [];
      const match = proc === 'embeddings'
        ? list.find((m) => m.provider !== 'anthropic' && m.model === loaded.external.embeddingModel) || list.find((m) => m.provider !== 'anthropic')
        : list.find((m) => m.model === loaded.external.model) || list[0];
      return match ? `external:${match.id}` : 'disabled';
    }
    const localModel = proc === 'embeddings' ? loaded.models.embedding : proc === 'chat' ? loaded.models.chat : loaded.models.context;
    return localModel ? `local:${localModel}` : 'disabled';
  }

  private async loadAll(): Promise<void> {
    if (!this.bridge?.settings) return;
    const loaded = await this.bridge.settings.get();
    if (loaded.ollamaEnabled && this.bridge.ollama?.listModels) {
      const models = await this.bridge.ollama.listModels();
      this.installedModels.set(models);
    }
    this.settings.set(loaded);
    this.draftModels.set({ ...loaded.models });
    this.draftProcesses.set({ ...loaded.processes });
    this.externalModels.set([...(loaded.externalModels || [])]);
    this.externalProviders.set([...(loaded.externalProviders || [])]);
    this.draftProcessModels.set({
      contextualization: this.resolveProcessSelection(loaded, 'contextualization'),
      chat: this.resolveProcessSelection(loaded, 'chat'),
      embeddings: this.resolveProcessSelection(loaded, 'embeddings'),
      review: this.resolveProcessSelection(loaded, 'review'),
    });
    this.externalProvider.set(loaded.externalProviders?.[0]?.provider || loaded.external.provider);
    this.externalBaseUrl.set(loaded.externalProviders?.[0]?.baseUrl || loaded.external.baseUrl);
  }

  protected localProcessOptions(proc: 'contextualization' | 'chat' | 'embeddings' | 'review'): string[] {
    const names = this.installedModels().map((m) => m.name);
    const sel = this.draftProcessModels()[proc];
    if (sel.startsWith('local:')) {
      const current = sel.slice('local:'.length);
      if (current && !names.includes(current)) return [current, ...names];
    }
    return names;
  }

  protected providerLabel(provider: string): string {
    const labels: Record<string, string> = {
      anthropic: 'Claude IA',
      gemini: 'Gemini',
      openai: 'OpenAI',
      openrouter: 'OpenRouter',
      'openai-compatible': 'OpenAI-Compatible',
    };
    return labels[provider] || provider;
  }

  protected modelOptions(current: string): string[] {
    const names = this.installedModels().map((m) => m.name);
    if (current && !names.includes(current)) {
      return [current, ...names];
    }
    return names;
  }

  protected formatSize(bytes: number): string {
    if (!bytes) return '';
    const gb = bytes / (1024 ** 3);
    if (gb >= 1) return `${gb.toFixed(1)} GB`;
    return `${Math.round(bytes / (1024 ** 2))} MB`;
  }

  protected async openDataDir(): Promise<void> {
    await this.bridge?.settings?.openDataDir();
  }

  protected async toggleOllama(enabled: boolean): Promise<void> {
    if (!this.bridge?.settings) return;
    this.busy.set(true);
    this.statusMessage.set(enabled ? 'Iniciando IA local...' : 'Desativando IA local...');
    try {
      const updated = await this.bridge.settings.update({ ollamaEnabled: enabled });
      this.settings.set(updated);
      if (enabled && this.bridge.ollama?.listModels) {
        this.installedModels.set(await this.bridge.ollama.listModels());
      } else {
        this.installedModels.set([]);
      }
      this.statusMessage.set(enabled ? 'IA local ativa.' : 'IA local desativada.');
    } finally {
      this.busy.set(false);
    }
  }

  protected async updateModel(role: 'context' | 'chat' | 'embedding', value: string): Promise<void> {
    const nextModels = { ...this.draftModels(), [role]: value };
    this.draftModels.set(nextModels);
    if (!this.bridge?.settings) return;
    try {
      const updated = await this.bridge.settings.update({ models: nextModels });
      this.settings.set(updated);
      this.draftModels.set({ ...updated.models });
      this.showStatus('Modelo atualizado e salvo com sucesso.');
    } catch {
      this.showStatus('Não foi possível salvar o modelo selecionado.', true, 0);
    }
  }

  protected async updateProcessSelection(
    processName: 'contextualization' | 'chat' | 'embeddings' | 'review',
    selection: string
  ): Promise<void> {
    const nextProcessModels = { ...this.draftProcessModels(), [processName]: selection };
    const nextProcesses = { ...this.draftProcesses() };
    const nextModels = { ...this.draftModels() };
    if (selection === 'disabled') {
      nextProcesses[processName] = 'disabled';
    } else if (selection.startsWith('local:')) {
      const modelName = selection.slice('local:'.length);
      nextProcesses[processName] = 'local';
      if (processName === 'embeddings') nextModels.embedding = modelName;
      else if (processName === 'chat') nextModels.chat = modelName;
      else nextModels.context = modelName;
    } else if (selection.startsWith('external:')) {
      nextProcesses[processName] = 'external';
    }
    this.draftProcessModels.set(nextProcessModels);
    this.draftProcesses.set(nextProcesses);
    this.draftModels.set(nextModels);
    if (!this.bridge?.settings) return;
    try {
      const updated = await this.bridge.settings.update({
        models: nextModels,
        processes: nextProcesses,
        processModels: nextProcessModels,
      });
      this.settings.set(updated);
      this.showStatus('Preferência de processo salva com sucesso.');
    } catch {
      this.showStatus('Não foi possível salvar a preferência do processo.', true, 0);
    }
  }

  protected providerExists(): boolean {
    return this.externalProviders().some((item) => item.provider === this.externalProvider());
  }

  protected selectedProviderHasKey(): boolean {
    return Boolean(this.externalProviders().find((item) => item.provider === this.externalProvider())?.hasApiKey);
  }

  protected validProviderDraft(): boolean {
    return (this.providerExists() || Boolean(this.externalApiKey().trim()))
      && (this.externalProvider() !== 'openai-compatible' || Boolean(this.externalBaseUrl().trim()));
  }

  protected async saveExternalProvider(): Promise<void> {
    if (!this.bridge?.settings || !this.validProviderDraft()) return;
    const provider = this.externalProvider();
    const baseUrl = this.externalBaseUrl().trim();
    const apiKey = this.externalApiKey().trim();
    const nextProviders = this.externalProviders().map((item) => ({
      provider: item.provider,
      baseUrl: item.provider === provider ? baseUrl : item.baseUrl
    }));
    const existingIndex = nextProviders.findIndex((item) => item.provider === provider);
    const draftProvider = { provider, baseUrl, ...(apiKey ? { apiKey } : {}) };
    if (existingIndex >= 0) nextProviders[existingIndex] = draftProvider;
    else nextProviders.push(draftProvider);
    this.busy.set(true);
    try {
      const updated = await this.bridge.settings.update({ externalProviders: nextProviders });
      this.settings.set(updated);
      this.externalModels.set([...(updated.externalModels || [])]);
      this.externalProviders.set([...(updated.externalProviders || [])]);
      this.externalApiKey.set('');
      this.showStatus('Provedor salvo. Você pode cadastrar vários modelos nele.');
    } catch {
      this.showStatus('Não foi possível salvar o provedor externo.', true, 0);
    } finally {
      this.busy.set(false);
    }
  }

  protected setProviderModelDraft(provider: string, model: string): void {
    this.providerModelDrafts.set({ ...this.providerModelDrafts(), [provider]: model });
  }

  protected async addExternalModel(provider: string): Promise<void> {
    const model = (this.providerModelDrafts()[provider] || '').trim();
    const providerConfig = this.externalProviders().find((item) => item.provider === provider);
    if (!model || !providerConfig || !this.bridge?.settings) return;
    const nextList = [
      ...this.externalModels().map((item) => ({ id: item.id, provider: item.provider, baseUrl: item.baseUrl, model: item.model })),
      { id: `ext-${Date.now()}`, provider, baseUrl: providerConfig.baseUrl, model }
    ];
    this.busy.set(true);
    try {
      const updated = await this.bridge.settings.update({ externalModels: nextList });
      this.settings.set(updated);
      this.externalModels.set([...(updated.externalModels || [])]);
      this.externalProviders.set([...(updated.externalProviders || [])]);
      this.setProviderModelDraft(provider, '');
      this.showStatus(`Modelo adicionado a ${this.providerLabel(provider)}.`);
    } catch {
      this.showStatus('Não foi possível adicionar o modelo externo.', true, 0);
    } finally {
      this.busy.set(false);
    }
  }

  protected async removeExternalModel(id: string): Promise<void> {
    if (!this.bridge?.settings) return;
    const nextList = this.externalModels()
      .filter((m) => m.id !== id)
      .map((m) => ({ id: m.id, provider: m.provider, baseUrl: m.baseUrl, model: m.model }));
    const nextProcessModels = { ...this.draftProcessModels() };
    const nextProcesses = { ...this.draftProcesses() };
    for (const key of ['contextualization', 'chat', 'embeddings', 'review'] as const) {
      if (nextProcessModels[key] === `external:${id}`) {
        nextProcessModels[key] = 'disabled';
        nextProcesses[key] = 'disabled';
      }
    }
    this.busy.set(true);
    try {
      const updated = await this.bridge.settings.update({
        externalModels: nextList,
        processModels: nextProcessModels,
        processes: nextProcesses,
      });
      this.settings.set(updated);
      this.externalModels.set([...(updated.externalModels || [])]);
      this.externalProviders.set([...(updated.externalProviders || [])]);
      this.draftProcessModels.set(nextProcessModels);
      this.draftProcesses.set(nextProcesses);
      this.showStatus('Modelo externo removido.');
    } catch {
      this.showStatus('Não foi possível remover o modelo externo.', true, 0);
    } finally {
      this.busy.set(false);
    }
  }

  protected async removeExternalProvider(provider: string): Promise<void> {
    if (!this.bridge?.settings) return;
    const removedModels = this.externalModels().filter((item) => item.provider === provider);
    const nextProviders = this.externalProviders()
      .filter((item) => item.provider !== provider)
      .map((item) => ({ provider: item.provider, baseUrl: item.baseUrl }));
    const nextModels = this.externalModels()
      .filter((item) => item.provider !== provider)
      .map(({ id, provider: modelProvider, baseUrl, model }) => ({ id, provider: modelProvider, baseUrl, model }));
    const nextProcessModels = { ...this.draftProcessModels() };
    const nextProcesses = { ...this.draftProcesses() };
    for (const key of ['contextualization', 'chat', 'embeddings', 'review'] as const) {
      if (removedModels.some((item) => nextProcessModels[key] === `external:${item.id}`)) {
        nextProcessModels[key] = 'disabled';
        nextProcesses[key] = 'disabled';
      }
    }
    this.busy.set(true);
    try {
      const updated = await this.bridge.settings.update({
        externalProviders: nextProviders,
        externalModels: nextModels,
        processModels: nextProcessModels,
        processes: nextProcesses
      });
      this.settings.set(updated);
      this.externalModels.set([...(updated.externalModels || [])]);
      this.externalProviders.set([...(updated.externalProviders || [])]);
      this.draftProcessModels.set(nextProcessModels);
      this.draftProcesses.set(nextProcesses);
      this.showStatus(`${this.providerLabel(provider)} removido.`);
    } catch {
      this.showStatus('Não foi possível remover o provedor externo.', true, 0);
    } finally {
      this.busy.set(false);
    }
  }

  protected changeProvider(provider: string): void {
    if (!['anthropic', 'gemini', 'openai', 'openrouter', 'openai-compatible'].includes(provider)) return;
    this.externalProvider.set(provider);
    const saved = this.externalProviders().find((item) => item.provider === provider);
    if (saved) this.externalBaseUrl.set(saved.baseUrl);
    else if (provider === 'anthropic') this.externalBaseUrl.set('https://api.anthropic.com');
    else if (provider === 'gemini') this.externalBaseUrl.set('https://generativelanguage.googleapis.com/v1beta');
    else if (provider === 'openai') this.externalBaseUrl.set('https://api.openai.com/v1');
    else if (provider === 'openrouter') this.externalBaseUrl.set('https://openrouter.ai/api/v1');
    else this.externalBaseUrl.set('');
    this.externalApiKey.set('');
  }

  protected apiKeyPlaceholder(): string {
    const placeholders: Record<string, string> = {
      anthropic: 'Chave da API Anthropic',
      gemini: 'Chave da API Gemini',
      openai: 'Chave da API OpenAI',
      openrouter: 'sk-or-…',
      'openai-compatible': 'Chave da API do provedor'
    };
    if (this.selectedProviderHasKey()) return 'Chave já salva; deixe em branco para manter';
    return placeholders[this.externalProvider()] || 'Chave de API';
  }

  protected async pullModel(name: string): Promise<void> {
    const clean = name.trim();
    if (!clean || !this.bridge?.ollama?.pullModel) return;
    this.pulling.set(true);
    this.pullProgress.set(`Iniciando download de ${clean}...`);
    try {
      const models = await this.bridge.ollama.pullModel(clean);
      this.installedModels.set(models);
      this.pullDraft.set('');
      this.pullProgress.set(`Modelo ${clean} instalado.`);
    } catch (err) {
      this.pullProgress.set(err instanceof Error ? err.message : 'Falha ao baixar modelo.');
    } finally {
      this.pulling.set(false);
    }
  }

  protected async deleteModel(name: string): Promise<void> {
    if (!this.bridge?.ollama?.deleteModel) return;
    this.busy.set(true);
    try {
      const models = await this.bridge.ollama.deleteModel(name);
      this.installedModels.set(models);
      this.statusMessage.set(`Modelo ${name} removido.`);
    } finally {
      this.busy.set(false);
    }
  }

}
