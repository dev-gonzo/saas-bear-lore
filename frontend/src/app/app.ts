import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { NavigationEnd, Router, RouterOutlet } from '@angular/router';
import { filter } from 'rxjs';
import { AppStateService, Workspace, WorkspaceResponse } from './app-state.service';

@Component({
  selector: 'app-root',
  imports: [RouterOutlet],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
      <div class="desktop-titlebar" aria-hidden="true"><span>Bear Lore</span></div>
      <main class="app-shell" [class.sidebar-collapsed]="sidebarCollapsed()" [class.focus-mode]="state.focusMode()">
        @if (!state.focusMode()) {
          <aside class="app-sidebar">
            <div class="sidebar-header">
              <a class="brand app-brand" href="/"><img [src]="state.theme() === 'light' ? '/logo-black.png' : '/icon.png'" alt="Bear Lore" /> <span>BEAR LORE</span></a>
              <button class="sidebar-toggle" type="button" (click)="sidebarCollapsed.set(!sidebarCollapsed())" [attr.aria-label]="sidebarCollapsed() ? 'Expandir navegação' : 'Recolher navegação'" [title]="sidebarCollapsed() ? 'Expandir menu' : 'Recolher menu'">☰</button>
            </div>
            <div class="workspace-picker">
              <button class="workspace-switcher" type="button" (click)="workspaceListOpen.set(!workspaceListOpen())" [attr.aria-expanded]="workspaceListOpen()">
                <small>UNIVERSO ATIVO</small>
                <strong>{{ state.workspaceName() ?? 'Selecione ou crie um universo' }}</strong>
                <span class="material-symbols-rounded workspace-chevron" [class.expanded]="workspaceListOpen()" aria-hidden="true">expand_more</span>
              </button>
              @if (workspaceListOpen()) {
                <div class="workspace-list" aria-label="Universos disponíveis">
                  @for (workspace of state.workspaces(); track workspace.id) {
                    <div class="workspace-entry" [class.active]="workspace.id === state.activeWorkspaceId()">
                      <button class="workspace-option" type="button" [class.active]="workspace.id === state.activeWorkspaceId()" [attr.aria-current]="workspace.id === state.activeWorkspaceId() ? 'true' : null" (click)="selectWorkspace(workspace)">
                        <strong>{{ workspace.name }}</strong>
                      </button>
                      @if (workspace.id === state.activeWorkspaceId()) {
                        <button class="workspace-edit-button" type="button" aria-label="Editar Universo" title="Editar Universo" (click)="openRenameModal()"><span class="material-symbols-rounded" aria-hidden="true">edit</span></button>
                      }
                    </div>
                  }
                  @if (state.workspaces().length === 0) { <p>Nenhum universo criado ainda.</p> }
                  <div class="workspace-list-footer">
                    <button class="workspace-add-button" type="button" (click)="openCreateUniverse()"><span class="material-symbols-rounded" aria-hidden="true">add</span><span>Novo Universo</span></button>
                  </div>
                  @if (state.workspaceError()) { <p class="workspace-list-error">{{ state.workspaceError() }}</p> }
                </div>
              }
            </div>
            <nav class="sidebar-nav" aria-label="Navegação principal">
              <button class="side-nav" [class.active]="selectedNav() === 'Visão Geral'" type="button" (click)="selectNav('Visão Geral')" title="Visão Geral"><b><span class="material-symbols-rounded" aria-hidden="true">home</span></b><span>Visão Geral</span></button>
              <p class="nav-label">UNIVERSO</p>
              <button class="side-nav" [class.active]="selectedNav() === 'Visão Universo'" type="button" (click)="selectNav('Visão Universo')" title="Visão Universo"><b><span class="material-symbols-rounded" aria-hidden="true">public</span></b><span>Visão Universo</span></button>
              <button class="side-nav" [class.active]="selectedNav() === 'Manuscritos'" type="button" (click)="selectNav('Manuscritos')" title="Manuscritos"><b><span class="material-symbols-rounded" aria-hidden="true">menu_book</span></b><span>Manuscritos</span></button>
              <button class="side-nav" [class.active]="selectedNav() === 'Conexões'" type="button" (click)="selectNav('Conexões')" title="Conexões"><b><span class="material-symbols-rounded" aria-hidden="true">account_tree</span></b><span>Conexões</span></button>
              <button class="side-nav" [class.active]="selectedNav() === 'Personagens'" type="button" (click)="selectNav('Personagens')" title="Personagens"><b><span class="material-symbols-rounded" aria-hidden="true">groups</span></b><span>Personagens</span></button>
              <button class="side-nav" [class.active]="selectedNav() === 'Locais'" type="button" (click)="selectNav('Locais')" title="Locais"><b><span class="material-symbols-rounded" aria-hidden="true">location_on</span></b><span>Locais</span></button>
              <button class="side-nav" [class.active]="selectedNav() === 'Chat do universo'" type="button" (click)="selectNav('Chat do universo')" title="Chat do universo"><b><span class="material-symbols-rounded" aria-hidden="true">forum</span></b><span>Chat</span></button>
              <button class="side-nav" [class.active]="selectedNav() === 'Fontes e Referências'" type="button" (click)="selectNav('Fontes e Referências')" title="Fontes e Referências"><b><span class="material-symbols-rounded" aria-hidden="true">bookmarks</span></b><span>Fontes e Referências</span></button>
            </nav>
            <div class="sidebar-footer">
              <button class="side-nav" [class.active]="selectedNav() === 'Configurações'" type="button" (click)="selectNav('Configurações')" title="Configurações"><b><span class="material-symbols-rounded" aria-hidden="true">settings</span></b><span>Configurações</span></button>
            </div>
          </aside>
        }
        <section class="app-main">
          <section class="app-content">
            <router-outlet />
          </section>
        </section>
      </main>

      @if (state.workspaceModalOpen()) {
        <div class="app-modal-backdrop" role="presentation" (click)="closeWorkspaceModal()">
          <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="workspace-modal-title" (click)="$event.stopPropagation()">
            <button class="modal-close" type="button" aria-label="Fechar" (click)="closeWorkspaceModal()">×</button>
            <p class="eyebrow">NOVO UNIVERSO</p>
            <h2 id="workspace-modal-title">Crie seu Universo</h2>
            <p>Reúna manuscritos e informações relacionadas em um único contexto.</p>
            <label for="workspace-name">Nome do Universo</label>
            <input class="form-control workspace-name-input" id="workspace-name" #workspaceInput [value]="workspaceDraft()" (input)="workspaceDraft.set(workspaceInput.value)" placeholder="Meu Universo" maxlength="120" autofocus />
            <p class="modal-error" [class.visible]="state.workspaceError()">{{ state.workspaceError() }}</p>
            <div class="modal-actions">
              <button type="button" (click)="closeWorkspaceModal()">Cancelar</button>
              <button class="btn btn-primary" type="button" (click)="createUniverse()">Criar Universo</button>
            </div>
          </section>
        </div>
      }

      @if (workspaceRenameModalOpen()) {
        <div class="app-modal-backdrop" role="presentation" (click)="closeRenameModal()">
          <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="workspace-rename-modal-title" (click)="$event.stopPropagation()">
            <button class="modal-close" type="button" aria-label="Fechar" (click)="closeRenameModal()">×</button>
            <p class="eyebrow">UNIVERSO ATIVO</p>
            <h2 id="workspace-rename-modal-title">Editar Universo</h2>
            <label for="workspace-rename">Nome do Universo</label>
            <input class="form-control workspace-name-input" id="workspace-rename" #workspaceRenameInput [value]="workspaceRenameDraft()" (input)="workspaceRenameDraft.set(workspaceRenameInput.value)" maxlength="120" autofocus />
            <p class="modal-error" [class.visible]="workspaceRenameError()">{{ workspaceRenameError() }}</p>
            <div class="modal-actions">
              <button type="button" (click)="closeRenameModal()">Cancelar</button>
              <button class="btn btn-primary" type="button" (click)="renameWorkspace()">Salvar alterações</button>
            </div>
          </section>
        </div>
      }
  `,
})
export class App {
  private readonly http = inject(HttpClient);
  private readonly router = inject(Router);
  protected readonly state = inject(AppStateService);

  protected readonly sidebarCollapsed = signal(false);
  protected readonly selectedNav = signal('Visão Geral');
  protected readonly workspaceListOpen = signal(false);
  protected readonly workspaceDraft = signal('');
  protected readonly workspaceRenameModalOpen = signal(false);
  protected readonly workspaceRenameDraft = signal('');
  protected readonly workspaceRenameError = signal('');

  constructor() {
    const desktop = (window as { bearLore?: { settings?: { get?: () => Promise<{ theme?: string }> } } }).bearLore;
    if (desktop?.settings?.get) {
      void desktop.settings.get().then((settings) => {
        this.state.setTheme(settings.theme === 'light' ? 'light' : 'dark');
      }).catch(() => this.state.setTheme('light'));
    } else {
      this.state.setTheme('light');
    }
    if (typeof document !== 'undefined') {
      document.documentElement.lang = 'pt-BR';
    }

    this.syncNavFromUrl(this.router.url);
    this.router.events.pipe(filter((e): e is NavigationEnd => e instanceof NavigationEnd)).subscribe((e) => {
      this.syncNavFromUrl(e.urlAfterRedirects);
    });

    this.state.loadMe();
  }

  private syncNavFromUrl(url: string): void {
    const items: Array<[string, string]> = [
      ['Configurações', '/configuracoes'],
      ['Manuscritos', '/manuscritos'],
      ['Visão Universo', '/universo'],
      ['Conexões', '/conexoes'],
      ['Personagens', '/personagens'],
      ['Locais', '/locais'],
      ['Chat do universo', '/chat'],
      ['Fontes e Referências', '/fontes-referencias'],
    ];
    const match = items.find(([, path]) => url === path || url.startsWith(`${path}/`));
    this.selectedNav.set(match?.[0] ?? 'Visão Geral');
  }

  protected selectNav(item: string): void {
    this.selectedNav.set(item);
    const routes: Record<string, string> = {
      'Visão Geral': '/',
      'Visão Universo': '/universo',
      Manuscritos: '/manuscritos',
      Conexões: '/conexoes',
      Personagens: '/personagens',
      Locais: '/locais',
      'Chat do universo': '/chat',
      'Fontes e Referências': '/fontes-referencias',
      Configurações: '/configuracoes',
    };
    void this.router.navigateByUrl(routes[item] ?? '/');
  }

  protected closeWorkspaceModal(): void {
    this.state.workspaceModalOpen.set(false);
    this.state.workspaceError.set('');
  }

  protected openCreateUniverse(): void {
    this.workspaceDraft.set('');
    this.state.workspaceError.set('');
    this.workspaceListOpen.set(false);
    this.state.workspaceModalOpen.set(true);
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

  protected createUniverse(): void {
    const name = this.workspaceDraft().trim();
    if (!name) {
      this.state.workspaceError.set('Informe um nome para o Universo.');
      return;
    }
    this.state.getTechnicalSession().subscribe({
      next: (session) => this.http.post<WorkspaceResponse>('/api/workspaces/personal', { name }, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
        next: (workspace) => this.activateCreatedWorkspace(workspace.id, session.csrfToken),
        error: () => this.state.workspaceError.set('Não foi possível criar o Universo. Tente novamente.'),
      }),
      error: () => this.state.workspaceError.set('Não foi possível validar o armazenamento local. Tente novamente.'),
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
      error: () => this.state.workspaceError.set('Universo criado, mas não foi possível ativá-lo. Selecione-o na lista.'),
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
        error: () => this.state.workspaceError.set('Não foi possível selecionar este Universo.'),
      }),
      error: () => this.state.workspaceError.set('Não foi possível validar o armazenamento local. Tente novamente.'),
    });
  }

  protected renameWorkspace(): void {
    const workspace = this.state.workspaces().find((item) => item.id === this.state.activeWorkspaceId());
    const name = this.workspaceRenameDraft().trim();
    if (!workspace || !name) {
      this.workspaceRenameError.set('Informe um nome para o Universo.');
      return;
    }
    this.state.getTechnicalSession().subscribe({
      next: (session) => this.http.patch<Workspace>(`/api/workspaces/${workspace.id}`, { name, expectedVersion: workspace.version }, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
        next: (renamed) => {
          this.state.workspaces.update((items) => items.map((item) => item.id === renamed.id ? renamed : item));
          this.state.workspaceName.set(renamed.name);
          this.closeRenameModal();
        },
        error: (response) => this.workspaceRenameError.set(response.status === 409 ? 'Este Universo mudou. Recarregue a lista e tente novamente.' : 'Não foi possível editar o Universo.'),
      }),
      error: () => this.workspaceRenameError.set('Não foi possível validar o armazenamento local. Tente novamente.'),
    });
  }
}
