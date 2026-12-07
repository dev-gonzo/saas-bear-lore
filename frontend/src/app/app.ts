import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { NavigationEnd, Router, RouterOutlet } from '@angular/router';
import { filter } from 'rxjs';
import { AppStateService, CurrentUser, Workspace, WorkspaceResponse } from './app-state.service';

@Component({
  selector: 'app-root',
  imports: [RouterOutlet],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (state.user(); as currentUser) {
      <main class="app-shell" [class.sidebar-collapsed]="sidebarCollapsed()" [class.focus-mode]="state.focusMode()">
        @if (!state.focusMode()) {
          <aside class="app-sidebar">
            <a class="brand app-brand" href="/"><img src="/icon.png" alt="Bear Lore" /> <span>BEAR LORE</span></a>
            <div class="workspace-picker">
              <button class="workspace-switcher" type="button" (click)="workspaceListOpen.set(!workspaceListOpen())" [attr.aria-expanded]="workspaceListOpen()">
                <small>ESPAÇO DE TRABALHO</small>
                <strong>{{ state.workspaceName() ?? 'Selecione um workspace' }}</strong>
                <i>⌄</i>
              </button>
              @if (workspaceListOpen()) {
                <div class="workspace-list" aria-label="Workspaces disponíveis">
                  @for (workspace of state.workspaces(); track workspace.id) {
                    <button type="button" [class.active]="workspace.id === state.activeWorkspaceId()" (click)="selectWorkspace(workspace)">
                      <strong>{{ workspace.name }}</strong>
                      <small>{{ workspace.role }}</small>
                    </button>
                  }
                  @if (state.workspaces().length === 0) { <p>Nenhum workspace disponível.</p> }
                  @if (state.activeWorkspaceId()) { <button class="workspace-rename-action" type="button" (click)="openRenameModal()">Renomear workspace ativo</button> }
                  @if (state.workspaceError()) { <p class="workspace-list-error">{{ state.workspaceError() }}</p> }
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
          @if (!state.focusMode()) {
            <header class="app-nav">
              <div class="d-flex align-items-center gap-3">
                <button class="sidebar-toggle" type="button" (click)="sidebarCollapsed.set(!sidebarCollapsed())" aria-label="Recolher navegação">☰</button>
                <span class="breadcrumb">Bear Lore / {{ selectedNav() }}</span>
              </div>
              <div class="dropdown">
                <button class="user-menu" type="button" (click)="menuOpen.set(!menuOpen())" [attr.aria-expanded]="menuOpen()" aria-label="Menu do usuário">
                  <span class="user-avatar">{{ initials(currentUser) }}</span>
                  <span class="d-none d-sm-inline">{{ displayName(currentUser) }}</span>
                </button>
                @if (menuOpen()) {
                  <div class="user-popover shadow">
                    <strong>{{ displayName(currentUser) }}</strong>
                    <small>{{ currentUser.email }}</small>
                    <hr />
                    <p>Idioma da interface</p>
                    <button type="button" [class.active]="state.locale() === 'pt-BR'" (click)="state.setLocale('pt-BR')">Português</button>
                    <button type="button" [class.active]="state.locale() === 'en'" (click)="state.setLocale('en')">English</button>
                    <p>Tema visual</p>
                    <button type="button" [class.active]="state.theme() === 'dark'" (click)="state.setTheme('dark')">Escuro</button>
                    <button type="button" [class.active]="state.theme() === 'light'" (click)="state.setTheme('light')">Claro</button>
                    <button type="button" (click)="logout()">Sair da conta</button>
                  </div>
                }
              </div>
            </header>
          }
          <section class="app-content">
            <router-outlet />
          </section>
        </section>
      </main>

      @if (state.workspaceModalOpen()) {
        <div class="app-modal-backdrop" role="presentation" (click)="closeWorkspaceModal()">
          <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="workspace-modal-title" (click)="$event.stopPropagation()">
            <button class="modal-close" type="button" aria-label="Fechar" (click)="closeWorkspaceModal()">×</button>
            <p class="eyebrow">NOVO WORKSPACE</p>
            <h2 id="workspace-modal-title">Crie seu espaço pessoal</h2>
            <p>Escolha um nome para começar a organizar suas histórias.</p>
            <label for="workspace-name">Nome do workspace</label>
            <input class="form-control workspace-name-input" id="workspace-name" #workspaceInput [value]="workspaceDraft()" (input)="workspaceDraft.set(workspaceInput.value)" placeholder="Meu espaço pessoal" maxlength="120" autofocus />
            <p class="modal-error" [class.visible]="state.workspaceError()">{{ state.workspaceError() }}</p>
            <div class="modal-actions">
              <button type="button" (click)="closeWorkspaceModal()">Cancelar</button>
              <button class="btn btn-primary" type="button" (click)="createWorkspace()">Criar workspace</button>
            </div>
          </section>
        </div>
      }

      @if (workspaceRenameModalOpen()) {
        <div class="app-modal-backdrop" role="presentation" (click)="closeRenameModal()">
          <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="workspace-rename-modal-title" (click)="$event.stopPropagation()">
            <button class="modal-close" type="button" aria-label="Fechar" (click)="closeRenameModal()">×</button>
            <p class="eyebrow">WORKSPACE ATIVO</p>
            <h2 id="workspace-rename-modal-title">Renomear workspace</h2>
            <label for="workspace-rename">Novo nome</label>
            <input class="form-control workspace-name-input" id="workspace-rename" #workspaceRenameInput [value]="workspaceRenameDraft()" (input)="workspaceRenameDraft.set(workspaceRenameInput.value)" maxlength="120" autofocus />
            <p class="modal-error" [class.visible]="workspaceRenameError()">{{ workspaceRenameError() }}</p>
            <div class="modal-actions">
              <button type="button" (click)="closeRenameModal()">Cancelar</button>
              <button class="btn btn-primary" type="button" (click)="renameWorkspace()">Salvar nome</button>
            </div>
          </section>
        </div>
      }
    } @else if (state.user() === null) {
      <main class="landing-page">
        <header class="container landing-nav py-3 d-flex align-items-center justify-content-between">
          <a class="brand" href="/"><img src="/icon.png" alt="Bear Lore" /> <span>BEAR LORE</span></a>
          <a class="btn btn-sm btn-outline-light" href="/auth/login">Entrar</a>
        </header>
        <section class="container hero py-5">
          <div class="row align-items-center g-5">
            <div class="col-lg-7 text-center">
              <p class="eyebrow">ESCRITA • CONHECIMENTO • CONEXÕES</p>
              <h1>Seu universo merece uma memória viva.</h1>
              <p class="hero-copy">Planeje, pesquise e escreva com uma inteligência que organiza conexões — sem substituir sua voz.</p>
              <div class="hero-actions d-flex flex-wrap justify-content-center gap-3">
                <a class="btn btn-primary btn-lg" href="/auth/register">Começar gratuitamente</a>
                <a class="btn btn-outline-light btn-lg" href="/auth/login">Já tenho uma conta</a>
              </div>
            </div>
            <div class="col-lg-5 text-center"><img class="hero-logo" src="/logo.png" alt="Bear Lore — Your knowledge, connected" /></div>
          </div>
        </section>
        <section class="container pb-5">
          <div class="row row-cols-1 row-cols-md-3 g-4">
            <div class="col"><article class="card feature-card h-100"><div class="card-body"><span>01</span><h2>Construa mundos</h2><p>Organize personagens, lugares, pistas e relações sem perder o fio narrativo.</p></div></article></div>
            <div class="col"><article class="card feature-card h-100"><div class="card-body"><span>02</span><h2>Escreva com foco</h2><p>Tenha seu planejamento, manuscrito e referências no mesmo espaço de trabalho.</p></div></article></div>
            <div class="col"><article class="card feature-card h-100"><div class="card-body"><span>03</span><h2>Decida sempre</h2><p>A IA propõe. A autoria, as escolhas e a palavra final continuam sendo suas.</p></div></article></div>
          </div>
        </section>
      </main>
    }
  `,
})
export class App {
  private readonly http = inject(HttpClient);
  private readonly router = inject(Router);
  protected readonly state = inject(AppStateService);

  protected readonly menuOpen = signal(false);
  protected readonly sidebarCollapsed = signal(false);
  protected readonly selectedNav = signal('Visão geral');
  protected readonly workspaceListOpen = signal(false);
  protected readonly workspaceDraft = signal('');
  protected readonly workspaceRenameModalOpen = signal(false);
  protected readonly workspaceRenameDraft = signal('');
  protected readonly workspaceRenameError = signal('');

  constructor() {
    const savedLocale = localStorage.getItem('bear-lore.locale');
    this.state.setLocale(savedLocale === 'en' ? 'en' : 'pt-BR');
    const savedTheme = localStorage.getItem('bear-lore.theme');
    this.state.setTheme(savedTheme === 'light' ? 'light' : 'dark');

    this.syncNavFromUrl(this.router.url);
    this.router.events.pipe(filter((e): e is NavigationEnd => e instanceof NavigationEnd)).subscribe((e) => {
      this.syncNavFromUrl(e.urlAfterRedirects);
    });

    this.state.loadMe();
  }

  private syncNavFromUrl(url: string): void {
    if (url.startsWith('/manuscritos')) {
      this.selectedNav.set('Manuscritos');
    } else if (url === '/' || url === '') {
      if (this.selectedNav() === 'Manuscritos') {
        this.selectedNav.set('Visão geral');
      }
    }
  }

  protected displayName(user: CurrentUser): string {
    return user.name?.trim() || user.email.split('@')[0];
  }

  protected selectNav(item: string): void {
    this.selectedNav.set(item);
    if (item === 'Manuscritos') {
      void this.router.navigate(['/manuscritos']);
    } else {
      void this.router.navigate(['/']);
    }
  }

  protected closeWorkspaceModal(): void {
    this.state.workspaceModalOpen.set(false);
    this.state.workspaceError.set('');
  }

  protected openRenameModal(): void {
    const workspace = this.state.workspaces().find((item) => item.id === this.state.activeWorkspaceId());
    if (!workspace) return;
    this.workspaceRenameDraft.set(workspace.name);
    this.workspaceRenameError.set('');
    this.workspaceListOpen.set(false);
    this.workspaceRenameModalOpen.set(true);
  }

  protected closeRenameModal(): void {
    this.workspaceRenameModalOpen.set(false);
    this.workspaceRenameError.set('');
  }

  protected createWorkspace(): void {
    const name = this.workspaceDraft().trim();
    if (!name) {
      this.state.workspaceError.set('Informe um nome para o workspace.');
      return;
    }
    this.state.getTechnicalSession().subscribe({
      next: (session) => this.http.post<WorkspaceResponse>('/api/workspaces/personal', { name }, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
        next: (workspace) => this.activateCreatedWorkspace(workspace.id, session.csrfToken),
        error: () => this.state.workspaceError.set('Não foi possível criar o workspace. Tente novamente.'),
      }),
      error: () => this.state.workspaceError.set('Sua sessão expirou. Entre novamente.'),
    });
  }

  private activateCreatedWorkspace(workspaceId: string, csrfToken: string): void {
    this.http.put<Workspace>('/api/session/workspace', { workspaceId }, { headers: { 'X-CSRF-Token': csrfToken } }).subscribe({
      next: (selected) => {
        this.state.activeWorkspaceId.set(selected.id);
        this.state.workspaceName.set(selected.name);
        this.workspaceDraft.set('');
        this.closeWorkspaceModal();
        this.state.loadWorkspaces();
      },
      error: () => this.state.workspaceError.set('Workspace criado, mas não foi possível ativá-lo. Tente selecioná-lo na lista.'),
    });
  }

  protected selectWorkspace(workspace: Workspace): void {
    if (workspace.id === this.state.activeWorkspaceId()) {
      this.workspaceListOpen.set(false);
      return;
    }
    this.state.workspaceError.set('');
    this.state.getTechnicalSession().subscribe({
      next: (session) => this.http.put<Workspace>('/api/session/workspace', { workspaceId: workspace.id }, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
        next: (selected) => {
          this.state.activeWorkspaceId.set(selected.id);
          this.state.workspaceName.set(selected.name);
          this.workspaceListOpen.set(false);
          if (this.router.url.startsWith('/manuscritos/')) {
            void this.router.navigate(['/manuscritos']);
          }
        },
        error: () => this.state.workspaceError.set('Não foi possível selecionar este workspace.'),
      }),
      error: () => this.state.workspaceError.set('Sua sessão expirou. Entre novamente.'),
    });
  }

  protected renameWorkspace(): void {
    const workspace = this.state.workspaces().find((item) => item.id === this.state.activeWorkspaceId());
    const name = this.workspaceRenameDraft().trim();
    if (!workspace || !name) {
      this.workspaceRenameError.set('Informe um nome para o workspace.');
      return;
    }
    this.state.getTechnicalSession().subscribe({
      next: (session) => this.http.patch<Workspace>(`/api/workspaces/${workspace.id}`, { name, expectedVersion: workspace.version }, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
        next: (renamed) => {
          this.state.workspaces.update((items) => items.map((item) => item.id === renamed.id ? renamed : item));
          this.state.workspaceName.set(renamed.name);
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
    this.state.getTechnicalSession().subscribe({
      next: (session) => this.http.post('/auth/logout', {}, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
        next: () => this.finishLogout(),
        error: () => this.finishLogout(),
      }),
      error: () => this.finishLogout(),
    });
  }

  private finishLogout(): void {
    this.menuOpen.set(false);
    this.state.focusMode.set(false);
    this.state.userSubject.set('');
    this.state.user.set(null);
  }
}
