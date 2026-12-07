import { HttpClient } from '@angular/common/http';
import { Injectable, inject, signal } from '@angular/core';
import { Observable } from 'rxjs';

export interface CurrentUser {
  name: string;
  email: string;
  workspaceId: string;
}

export interface TechnicalSession {
  subject: string;
  csrfToken: string;
}

export interface Workspace {
  id: string;
  name: string;
  role: string;
  version: number;
}

export interface WorkspaceResponse extends Workspace {
  created: boolean;
}

export interface WorkspaceListResponse {
  items: Workspace[];
}

export interface Work {
  id: string;
  workspaceId: string;
  universeId: string | null;
  title: string;
  synopsis: string;
  genre: string;
  authors: string[];
  language: string;
  restricted: boolean;
  version: number;
  archivedAt?: string;
  chapterCount?: number;
}

export interface SectionNode {
  id: string;
  manuscriptId: string;
  parentId: string | null;
  sectionType: 'PART' | 'CHAPTER' | 'SCENE';
  title: string;
  position: number;
  version: number;
  children?: SectionNode[];
}

export interface ManuscriptOutline {
  manuscriptId: string;
  workId: string;
  parts: SectionNode[];
  chapters: SectionNode[];
}

@Injectable({ providedIn: 'root' })
export class AppStateService {
  private readonly http = inject(HttpClient);

  readonly user = signal<CurrentUser | null | undefined>(undefined);
  readonly userSubject = signal('');
  readonly locale = signal<'pt-BR' | 'en'>('pt-BR');
  readonly theme = signal<'dark' | 'light'>('dark');
  readonly activeWorkspaceId = signal<string | null>(null);
  readonly workspaceName = signal<string | null>(null);
  readonly workspaces = signal<Workspace[]>([]);
  readonly workspaceError = signal('');
  readonly workspaceModalOpen = signal(false);
  readonly focusMode = signal(false);

  constructor() {
    if (typeof document !== 'undefined') {
      document.addEventListener('fullscreenchange', () => {
        if (!document.fullscreenElement && this.focusMode()) {
          this.focusMode.set(false);
        }
      });
    }
  }

  loadMe(): void {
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

  loadWorkspaces(): void {
    this.http.get<WorkspaceListResponse>('/api/workspaces').subscribe({
      next: ({ items }) => {
        this.workspaces.set(items);
        const current = items.find((w) => w.id === this.activeWorkspaceId());
        if (current) {
          this.workspaceName.set(current.name);
        } else if (items.length > 0) {
          this.getTechnicalSession().subscribe({
            next: (session) => {
              this.http.put<Workspace>('/api/session/workspace', { workspaceId: items[0].id }, {
                headers: { 'X-CSRF-Token': session.csrfToken },
              }).subscribe({
                next: (selected) => {
                  this.activeWorkspaceId.set(selected.id);
                  this.workspaceName.set(selected.name);
                },
              });
            },
          });
        } else {
          this.workspaceName.set(null);
        }
      },
      error: () => {
        this.workspaces.set([]);
        this.workspaceName.set(null);
        this.workspaceError.set('Não foi possível carregar os workspaces.');
      },
    });
  }

  getTechnicalSession(): Observable<TechnicalSession> {
    return this.http.get<TechnicalSession>('/api/technical/session');
  }

  setLocale(locale: 'pt-BR' | 'en'): void {
    this.locale.set(locale);
    localStorage.setItem('bear-lore.locale', locale);
    document.documentElement.lang = locale;
  }

  setTheme(theme: 'dark' | 'light'): void {
    this.theme.set(theme);
    localStorage.setItem('bear-lore.theme', theme);
    document.documentElement.dataset['theme'] = theme;
  }

  toggleFocusMode(): void {
    const next = !this.focusMode();
    this.focusMode.set(next);
    if (typeof document === 'undefined') return;
    if (next) {
      if (!document.fullscreenElement && document.documentElement?.requestFullscreen) {
        void document.documentElement.requestFullscreen().catch(() => {});
      }
    } else if (document.fullscreenElement && document.exitFullscreen) {
      void document.exitFullscreen().catch(() => {});
    }
  }
}
