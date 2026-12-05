import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { RouterOutlet } from '@angular/router';
import { clearLocalDraft, loadLocalDraft, saveLocalDraft } from './draft-store';

interface CurrentUser { name: string; email: string; workspaceId: string; }
interface TechnicalSession { subject: string; csrfToken: string; }
interface Workspace { id: string; name: string; role: string; version: number; }
interface WorkspaceResponse extends Workspace { created: boolean; }
interface WorkspaceListResponse { items: Workspace[]; }

@Component({
  selector: 'app-root',
  imports: [RouterOutlet],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (user(); as currentUser) {
      <main class="app-shell" [class.sidebar-collapsed]="sidebarCollapsed()" [class.focus-mode]="focusMode()">
        @if (!focusMode()) {
        <aside class="app-sidebar">
          <a class="brand app-brand" href="/"><img src="/icon.png" alt="Bear Lore" /> <span>BEAR LORE</span></a>
          <div class="workspace-picker">
            <button class="workspace-switcher" type="button" (click)="workspaceListOpen.set(!workspaceListOpen())" [attr.aria-expanded]="workspaceListOpen()"><small>ESPAÇO DE TRABALHO</small><strong>{{ workspaceName() ?? 'Selecione um workspace' }}</strong><i>⌄</i></button>
            @if (workspaceListOpen()) {
              <div class="workspace-list" aria-label="Workspaces disponíveis">
                @for (workspace of workspaces(); track workspace.id) { <button type="button" [class.active]="workspace.id === activeWorkspaceId()" (click)="selectWorkspace(workspace)"><strong>{{ workspace.name }}</strong><small>{{ workspace.role }}</small></button> }
                @if (workspaces().length === 0) { <p>Nenhum workspace disponível.</p> }
                @if (activeWorkspaceId()) { <button class="workspace-rename-action" type="button" (click)="openRenameModal()">Renomear workspace ativo</button> }
                @if (workspaceError()) { <p class="workspace-list-error">{{ workspaceError() }}</p> }
              </div>
            }
          </div>
          <nav aria-label="Navegação principal">
            <p class="nav-label">ESPAÇO DE ESCRITA</p>
            <button class="side-nav" [class.active]="selectedNav() === 'Visão geral'" type="button" (click)="selectNav('Visão geral')"><b>⌂</b><span>Visão geral</span></button>
            <button class="side-nav" [class.active]="selectedNav() === 'Universos'" type="button" (click)="selectNav('Universos')"><b>◎</b><span>Universos</span></button>
            <button class="side-nav" [class.active]="selectedNav() === 'Manuscritos'" type="button" (click)="selectNav('Manuscritos')"><b>▤</b><span>Manuscritos</span></button>
            <button class="side-nav" [class.active]="selectedNav() === 'Planejamento'" type="button" (click)="selectNav('Planejamento')"><b>⌘</b><span>Planejamento</span></button>
            <p class="nav-label">INTELIGÊNCIA LITERÁRIA</p>
            <button class="side-nav" [class.active]="selectedNav() === 'Catálogos'" type="button" (click)="selectNav('Catálogos')"><b>☷</b><span>Catálogos</span></button>
            <button class="side-nav" [class.active]="selectedNav() === 'Conexões'" type="button" (click)="selectNav('Conexões')"><b>⌁</b><span>Conexões</span></button>
            <button class="side-nav" [class.active]="selectedNav() === 'Curadoria'" type="button" (click)="selectNav('Curadoria')"><b>✓</b><span>Curadoria</span></button>
            <p class="nav-label">RECURSOS</p>
            <button class="side-nav" [class.active]="selectedNav() === 'Pesquisa'" type="button" (click)="selectNav('Pesquisa')"><b>⌕</b><span>Pesquisa</span></button>
            <button class="side-nav" [class.active]="selectedNav() === 'Artefatos'" type="button" (click)="selectNav('Artefatos')"><b>□</b><span>Artefatos</span></button>
          </nav>
        </aside>
        }
        <section class="app-main">
          @if (!focusMode()) {
          <header class="app-nav">
            <div class="d-flex align-items-center gap-3"><button class="sidebar-toggle" type="button" (click)="sidebarCollapsed.set(!sidebarCollapsed())" aria-label="Recolher navegação">☰</button><span class="breadcrumb">Bear Lore / {{ selectedNav() }}</span></div>
            <div class="dropdown">
              <button class="user-menu" type="button" (click)="menuOpen.set(!menuOpen())" [attr.aria-expanded]="menuOpen()" aria-label="Menu do usuário">
                <span class="user-avatar">{{ initials(currentUser) }}</span>
                <span class="d-none d-sm-inline">{{ displayName(currentUser) }}</span>
              </button>
              @if (menuOpen()) {
                <div class="user-popover shadow">
                  <strong>{{ displayName(currentUser) }}</strong><small>{{ currentUser.email }}</small>
                  <hr /><p>Idioma da interface</p><button type="button" [class.active]="locale() === 'pt-BR'" (click)="setLocale('pt-BR')">Português</button><button type="button" [class.active]="locale() === 'en'" (click)="setLocale('en')">English</button><p>Tema visual</p><button type="button" [class.active]="theme() === 'dark'" (click)="setTheme('dark')">Escuro</button><button type="button" [class.active]="theme() === 'light'" (click)="setTheme('light')">Claro</button><button type="button" (click)="logout()">Sair da conta</button>
                </div>
              }
            </div>
          </header>
          }
          <section class="app-content">
            @if (selectedNav() === 'Manuscritos') {
              <section class="dashboard-card manuscript-editor" aria-label="Editor de cena">
                <div class="d-flex flex-wrap align-items-center justify-content-between gap-2 mb-3">
                  <div>
                    <p class="eyebrow">MANUSCRITO</p>
                    <h2>Editor de cena</h2>
                  </div>
                  <div class="d-flex align-items-center gap-2">
                    <span class="badge text-bg-secondary" data-testid="save-status">{{ saveStatus() }}</span>
                    <button class="btn btn-sm btn-outline-secondary" type="button" data-testid="insert-emdash-btn" aria-label="Inserir travessão" title="Inserir travessão (Ctrl+Alt+-)" (click)="insertEmDash(editorArea)">—</button>
                    <button class="btn btn-sm btn-outline-secondary" type="button" (click)="toggleFocusMode()">
                      {{ focusMode() ? 'Sair do modo foco' : 'Modo foco' }}
                    </button>
                  </div>
                </div>
                <div class="d-flex flex-wrap gap-2 mb-3">
                  <input class="form-control form-control-sm" style="max-width: 22rem" placeholder="ID da cena (UUID)" [value]="editorSceneId()" #sceneIdInput (input)="setEditorSceneId(sceneIdInput.value)" aria-label="ID da cena" />
                  <input class="form-control form-control-sm" style="max-width: 8rem" type="number" min="1" [value]="editorVersion()" #sceneVerInput (input)="editorVersion.set(+sceneVerInput.value || 1)" aria-label="Versão da cena" />
                </div>
                @if (recoveredDraftNotice()) {
                  <p class="text-info small mb-2" data-testid="draft-recovered">{{ recoveredDraftNotice() }}</p>
                }
                <textarea class="form-control manuscript-textarea" rows="10" [value]="editorText()" #editorArea (input)="onEditorInput(editorArea.value)" (keydown)="onEditorKeydown($event, editorArea)" placeholder="Escreva sua cena aqui..." aria-label="Texto da cena"></textarea>
              </section>
            } @else {
            <div class="dashboard-heading"><div><p class="eyebrow">SEU ESPAÇO DE ESCRITA</p><h1>Seu universo começa aqui.</h1><p class="home-copy">Continue escrevendo, organize suas histórias e descubra novas conexões.</p></div><button class="btn btn-primary" type="button" (click)="openWorkspaceModal()">+ Criar workspace</button></div>
            <div class="metrics-grid"><article class="metric-card"><span>UNIVERSOS</span><strong>0</strong><small>Espaços literários</small></article><article class="metric-card"><span>OBRAS</span><strong>0</strong><small>Nenhuma em andamento</small></article><article class="metric-card"><span>PALAVRAS ESCRITAS</span><strong>0</strong><small>Comece seu primeiro texto</small></article><article class="metric-card"><span>CURADORIA</span><strong>0</strong><small>Sugestões aguardando análise</small></article></div>
            <div class="dashboard-split"><article class="dashboard-card"><h2>Continue escrevendo</h2><div class="empty-work"><div>✦</div><h3>Seu primeiro capítulo espera por você.</h3><p>Crie um universo e dê início à sua história quando estiver pronto.</p></div></article><article class="dashboard-card"><h2>Atividade de escrita</h2><strong class="activity-number">0 <small>palavras</small></strong><div class="activity-chart"><i></i><i></i><i></i><i></i><i></i><i></i><i></i></div><div class="chart-labels"><span>Seg</span><span>Ter</span><span>Qua</span><span>Qui</span><span>Sex</span><span>Sáb</span><span>Dom</span></div></article></div>
            <div class="dashboard-split bottom-row"><article class="dashboard-card"><h2>Inteligência narrativa</h2><p>A IA ajudará a revelar conexões e sugestões sempre sob sua curadoria.</p><span class="coming-soon">EM BREVE</span></article><article class="dashboard-card"><h2>Conta</h2><p>{{ currentUser.email }}</p><div class="account-status"><span></span> Sessão protegida</div></article></div>
            }
          </section>
        </section>
      </main>
      @if (workspaceModalOpen()) {
        <div class="app-modal-backdrop" role="presentation" (click)="closeWorkspaceModal()">
          <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="workspace-modal-title" (click)="$event.stopPropagation()">
            <button class="modal-close" type="button" aria-label="Fechar" (click)="closeWorkspaceModal()">×</button>
            <p class="eyebrow">NOVO WORKSPACE</p><h2 id="workspace-modal-title">Crie seu espaço pessoal</h2>
            <p>Escolha um nome para começar a organizar suas histórias.</p>
            <label for="workspace-name">Nome do workspace</label>
            <input class="form-control workspace-name-input" id="workspace-name" #workspaceInput [value]="workspaceDraft()" (input)="workspaceDraft.set(workspaceInput.value)" placeholder="Meu espaço pessoal" maxlength="120" autofocus />
            <p class="modal-error" [class.visible]="workspaceError()">{{ workspaceError() }}</p>
            <div class="modal-actions"><button type="button" (click)="closeWorkspaceModal()">Cancelar</button><button class="btn btn-primary" type="button" (click)="createWorkspace()">Criar workspace</button></div>
          </section>
        </div>
      }
      @if (workspaceRenameModalOpen()) {
        <div class="app-modal-backdrop" role="presentation" (click)="closeRenameModal()">
          <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="workspace-rename-modal-title" (click)="$event.stopPropagation()">
            <button class="modal-close" type="button" aria-label="Fechar" (click)="closeRenameModal()">×</button>
            <p class="eyebrow">WORKSPACE ATIVO</p><h2 id="workspace-rename-modal-title">Renomear workspace</h2>
            <label for="workspace-rename">Novo nome</label>
            <input class="form-control workspace-name-input" id="workspace-rename" #workspaceRenameInput [value]="workspaceRenameDraft()" (input)="workspaceRenameDraft.set(workspaceRenameInput.value)" maxlength="120" autofocus />
            <p class="modal-error" [class.visible]="workspaceRenameError()">{{ workspaceRenameError() }}</p>
            <div class="modal-actions"><button type="button" (click)="closeRenameModal()">Cancelar</button><button class="btn btn-primary" type="button" (click)="renameWorkspace()">Salvar nome</button></div>
          </section>
        </div>
      }
    } @else if (user() === null) {
      <main class="landing-page">
        <header class="container landing-nav py-3 d-flex align-items-center justify-content-between">
          <a class="brand" href="/"><img src="/icon.png" alt="Bear Lore" /> <span>BEAR LORE</span></a>
          <a class="btn btn-sm btn-outline-light" href="/auth/login">Entrar</a>
        </header>
        <section class="container hero py-5"><div class="row align-items-center g-5"><div class="col-lg-7 text-center"><p class="eyebrow">ESCRITA • CONHECIMENTO • CONEXÕES</p><h1>Seu universo merece uma memória viva.</h1><p class="hero-copy">Planeje, pesquise e escreva com uma inteligência que organiza conexões — sem substituir sua voz.</p><div class="hero-actions d-flex flex-wrap justify-content-center gap-3"><a class="btn btn-primary btn-lg" href="/auth/register">Começar gratuitamente</a><a class="btn btn-outline-light btn-lg" href="/auth/login">Já tenho uma conta</a></div></div><div class="col-lg-5 text-center"><img class="hero-logo" src="/logo.png" alt="Bear Lore — Your knowledge, connected" /></div></div></section>
        <section class="container pb-5"><div class="row row-cols-1 row-cols-md-3 g-4"><div class="col"><article class="card feature-card h-100"><div class="card-body"><span>01</span><h2>Construa mundos</h2><p>Organize personagens, lugares, pistas e relações sem perder o fio narrativo.</p></div></article></div><div class="col"><article class="card feature-card h-100"><div class="card-body"><span>02</span><h2>Escreva com foco</h2><p>Tenha seu planejamento, manuscrito e referências no mesmo espaço de trabalho.</p></div></article></div><div class="col"><article class="card feature-card h-100"><div class="card-body"><span>03</span><h2>Decida sempre</h2><p>A IA propõe. A autoria, as escolhas e a palavra final continuam sendo suas.</p></div></article></div></div></section>
      </main>
    }
    <router-outlet />
  `,
})
export class App {
  private readonly http = inject(HttpClient);
  protected readonly user = signal<CurrentUser | null | undefined>(undefined);
  protected readonly locale = signal<'pt-BR' | 'en'>('pt-BR');
  protected readonly theme = signal<'dark' | 'light'>('dark');
  protected readonly menuOpen = signal(false);
  protected readonly sidebarCollapsed = signal(false);
  protected readonly selectedNav = signal('Visão geral');
  protected readonly workspaceName = signal<string | null>(null);
  protected readonly activeWorkspaceId = signal<string | null>(null);
  protected readonly workspaces = signal<Workspace[]>([]);
  protected readonly workspaceListOpen = signal(false);
  protected readonly workspaceModalOpen = signal(false);
  protected readonly workspaceDraft = signal('');
  protected readonly workspaceError = signal('');
  protected readonly workspaceRenameModalOpen = signal(false);
  protected readonly workspaceRenameDraft = signal('');
  protected readonly workspaceRenameError = signal('');
  protected readonly focusMode = signal(false);
  protected readonly editorSceneId = signal('');
  protected readonly editorVersion = signal(1);
  protected readonly editorText = signal('');
  protected readonly saveStatus = signal('Pronto');
  protected readonly recoveredDraftNotice = signal('');
  private readonly userSubject = signal('');
  private autosaveTimer: ReturnType<typeof setTimeout> | null = null;

  constructor() {
    const savedLocale = localStorage.getItem('bear-lore.locale');
    this.setLocale(savedLocale === 'en' ? 'en' : 'pt-BR');
    const savedTheme = localStorage.getItem('bear-lore.theme');
    this.setTheme(savedTheme === 'light' ? 'light' : 'dark');
    this.http.get<CurrentUser>('/api/me').subscribe({
      next: (user) => {
        this.user.set(user);
        this.activeWorkspaceId.set(user.workspaceId || null);
        this.loadWorkspaces();
        this.http.get<TechnicalSession>('/api/technical/session').subscribe({
          next: (tech) => this.userSubject.set(tech.subject || ''),
        });
      },
      error: () => this.user.set(null),
    });
  }

  protected displayName(user: CurrentUser): string { return user.name?.trim() || user.email.split('@')[0]; }
  protected setLocale(locale: 'pt-BR' | 'en'): void { this.locale.set(locale); localStorage.setItem('bear-lore.locale', locale); document.documentElement.lang = locale; }
  protected setTheme(theme: 'dark' | 'light'): void { this.theme.set(theme); localStorage.setItem('bear-lore.theme', theme); document.documentElement.dataset['theme'] = theme; }
  protected selectNav(item: string): void { this.selectedNav.set(item); }
  protected toggleFocusMode(): void { this.focusMode.update((value) => !value); }
  protected setEditorSceneId(sceneId: string): void {
    const trimmed = sceneId.trim();
    this.editorSceneId.set(trimmed);
    this.recoveredDraftNotice.set('');
    const subject = this.userSubject();
    if (subject && trimmed) {
      void loadLocalDraft(subject, trimmed).then((draft) => {
        if (draft && draft.subject === subject) {
          this.editorText.set(draft.text);
          this.recoveredDraftNotice.set('Rascunho local recuperado do navegador.');
        }
      });
    }
  }
  protected insertEmDash(textarea: HTMLTextAreaElement): void {
    const start = textarea.selectionStart ?? textarea.value.length;
    const end = textarea.selectionEnd ?? textarea.value.length;
    const next = textarea.value.slice(0, start) + '\u2014' + textarea.value.slice(end);
    textarea.value = next;
    const pos = start + 1;
    textarea.setSelectionRange(pos, pos);
    textarea.focus();
    this.onEditorInput(next);
  }
  protected onEditorKeydown(event: KeyboardEvent, textarea: HTMLTextAreaElement): void {
    if (event.isComposing || event.getModifierState('AltGraph')) {
      return;
    }
    const isDashKey = event.code === 'Minus' || event.code === 'NumpadSubtract' || event.key === '-';
    if (event.ctrlKey && event.altKey && !event.shiftKey && !event.metaKey && isDashKey) {
      event.preventDefault();
      this.insertEmDash(textarea);
    }
  }
  protected onEditorInput(text: string): void {
    this.editorText.set(text);
    const subject = this.userSubject();
    const sceneId = this.editorSceneId();
    if (subject && sceneId) {
      void saveLocalDraft(subject, sceneId, text);
    }
    if (this.autosaveTimer) {
      clearTimeout(this.autosaveTimer);
    }
    if (!sceneId) {
      return;
    }
    this.saveStatus.set('Salvando...');
    this.autosaveTimer = setTimeout(() => this.flushAutosave(sceneId, text), 350);
  }
  private flushAutosave(sceneId: string, text: string): void {
    const paragraphs = text.split(/\r?\n/).map((line) => ({
      type: 'paragraph',
      content: line ? [{ type: 'text', text: line }] : [],
    }));
    const payload = { content: { type: 'doc', content: paragraphs }, expectedVersion: this.editorVersion() };
    this.http.get<TechnicalSession>('/api/technical/session').subscribe({
      next: (session) => {
        this.userSubject.set(session.subject || '');
        this.http.put<{ version: number }>(`/api/scenes/${sceneId}/content`, payload, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
          next: (res) => {
            this.editorVersion.set(res.version);
            this.saveStatus.set('Salvo');
            this.recoveredDraftNotice.set('');
            if (session.subject) {
              void clearLocalDraft(session.subject, sceneId);
            }
          },
          error: () => this.saveStatus.set('Falha ao salvar'),
        });
      },
      error: () => this.saveStatus.set('Falha ao salvar'),
    });
  }
  protected openWorkspaceModal(): void { this.workspaceDraft.set(''); this.workspaceError.set(''); this.workspaceModalOpen.set(true); }
  protected closeWorkspaceModal(): void { this.workspaceModalOpen.set(false); this.workspaceError.set(''); }
  protected openRenameModal(): void {
    const workspace = this.workspaces().find((item) => item.id === this.activeWorkspaceId());
    if (!workspace) { return; }
    this.workspaceRenameDraft.set(workspace.name);
    this.workspaceRenameError.set('');
    this.workspaceListOpen.set(false);
    this.workspaceRenameModalOpen.set(true);
  }
  protected closeRenameModal(): void { this.workspaceRenameModalOpen.set(false); this.workspaceRenameError.set(''); }
  protected createWorkspace(): void {
    const name = this.workspaceDraft().trim();
    if (!name) { this.workspaceError.set('Informe um nome para o workspace.'); return; }
    this.http.get<TechnicalSession>('/api/technical/session').subscribe({
      next: (session) => this.http.post<WorkspaceResponse>('/api/workspaces/personal', { name }, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
        next: (workspace) => this.activateCreatedWorkspace(workspace.id, session.csrfToken),
        error: () => this.workspaceError.set('Não foi possível criar o workspace. Tente novamente.'),
      }),
      error: () => this.workspaceError.set('Sua sessão expirou. Entre novamente.'),
    });
  }
  private activateCreatedWorkspace(workspaceId: string, csrfToken: string): void {
    this.http.put<Workspace>('/api/session/workspace', { workspaceId }, { headers: { 'X-CSRF-Token': csrfToken } }).subscribe({
      next: (selected) => {
        this.activeWorkspaceId.set(selected.id);
        this.workspaceName.set(selected.name);
        this.selectedNav.set('Visão geral');
        this.closeWorkspaceModal();
        this.loadWorkspaces();
      },
      error: () => this.workspaceError.set('Workspace criado, mas não foi possível ativá-lo. Tente selecioná-lo na lista.'),
    });
  }
  private loadWorkspaces(): void {
    this.http.get<WorkspaceListResponse>('/api/workspaces').subscribe({
      next: ({ items }) => {
        this.workspaces.set(items);
        this.workspaceName.set(items.find((workspace) => workspace.id === this.activeWorkspaceId())?.name ?? null);
      },
      error: () => { this.workspaces.set([]); this.workspaceName.set(null); this.workspaceError.set('Não foi possível carregar os workspaces.'); },
    });
  }
  protected selectWorkspace(workspace: Workspace): void {
    if (workspace.id === this.activeWorkspaceId()) { this.workspaceListOpen.set(false); return; }
    this.workspaceError.set('');
    this.http.get<TechnicalSession>('/api/technical/session').subscribe({
      next: (session) => this.http.put<Workspace>('/api/session/workspace', { workspaceId: workspace.id }, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
        next: (selected) => {
          this.activeWorkspaceId.set(selected.id);
          this.workspaceName.set(selected.name);
          this.selectedNav.set('Visão geral');
          this.workspaceListOpen.set(false);
        },
        error: () => this.workspaceError.set('Não foi possível selecionar este workspace.'),
      }),
      error: () => this.workspaceError.set('Sua sessão expirou. Entre novamente.'),
    });
  }
  protected renameWorkspace(): void {
    const workspace = this.workspaces().find((item) => item.id === this.activeWorkspaceId());
    const name = this.workspaceRenameDraft().trim();
    if (!workspace || !name) { this.workspaceRenameError.set('Informe um nome para o workspace.'); return; }
    this.http.get<TechnicalSession>('/api/technical/session').subscribe({
      next: (session) => this.http.patch<Workspace>(`/api/workspaces/${workspace.id}`, { name, expectedVersion: workspace.version }, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
        next: (renamed) => {
          this.workspaces.update((items) => items.map((item) => item.id === renamed.id ? renamed : item));
          this.workspaceName.set(renamed.name);
          this.closeRenameModal();
        },
        error: (response) => this.workspaceRenameError.set(response.status === 409 ? 'Este workspace mudou. Recarregue a lista e tente novamente.' : 'Não foi possível renomear o workspace.'),
      }),
      error: () => this.workspaceRenameError.set('Sua sessão expirou. Entre novamente.'),
    });
  }
  protected initials(user: CurrentUser): string {
    return this.displayName(user).split(/\s+/).filter(Boolean).slice(0, 2).map((part) => part[0]).join('').toUpperCase();
  }
  protected logout(): void {
    this.http.get<TechnicalSession>('/api/technical/session').subscribe({
      next: (session) => this.http.post('/auth/logout', {}, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({ next: () => this.finishLogout(), error: () => this.finishLogout() }),
      error: () => this.finishLogout(),
    });
  }
  private finishLogout(): void { this.menuOpen.set(false); this.focusMode.set(false); this.userSubject.set(''); this.user.set(null); }
}
