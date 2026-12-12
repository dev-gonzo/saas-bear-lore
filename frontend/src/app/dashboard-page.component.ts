import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal } from '@angular/core';
import { Router } from '@angular/router';
import { AppStateService } from './app-state.service';

interface DashboardWork {
  id: string;
  title: string;
  updatedAt: string;
  chapterCount: number;
  isImported: boolean;
  lastSectionId?: string;
  lastSectionTitle?: string;
}

interface DashboardActivityDay {
  date: string;
  words: number;
}

interface DashboardOverview {
  universes: number;
  works: number;
  importedWorks: number;
  writtenWords: number;
  connections: number;
  recentWorks: DashboardWork[];
  activity: DashboardActivityDay[];
}

interface ActivityBar extends DashboardActivityDay {
  label: string;
  height: number;
}

@Component({
  selector: 'app-dashboard-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="dashboard-heading">
      <div>
        <p class="eyebrow">SEU UNIVERSO DE ESCRITA</p>
        <h1>Visão Geral</h1>
        <p class="home-copy">Acompanhe seus universos, manuscritos e o progresso da sua escrita.</p>
      </div>
    </div>

    @if (error()) {
      <div class="dashboard-load-error" role="alert">
        <span class="material-symbols-rounded" aria-hidden="true">warning</span>
        <span>{{ error() }}</span>
        <button type="button" (click)="reload()">Tentar novamente</button>
      </div>
    }

    <div class="metrics-grid dashboard-metrics">
      <article class="metric-card dashboard-metric">
        <span><span class="material-symbols-rounded" aria-hidden="true">public</span> UNIVERSOS</span>
        <strong>{{ loading() ? '—' : formatNumber(overview()?.universes ?? 0) }}</strong>
        <small>Universos ativos</small>
      </article>
      <article class="metric-card dashboard-metric">
        <span><span class="material-symbols-rounded" aria-hidden="true">menu_book</span> MANUSCRITOS</span>
        <strong>{{ loading() ? '—' : formatNumber(overview()?.works ?? 0) }}</strong>
        <small>Manuscritos no universo</small>
      </article>
      <article class="metric-card dashboard-metric">
        <span><span class="material-symbols-rounded" aria-hidden="true">stylus</span> PALAVRAS ESCRITAS</span>
        <strong>{{ loading() ? '—' : formatNumber(overview()?.writtenWords ?? 0) }}</strong>
        <small>Palavras escritas no universo</small>
      </article>
      <article class="metric-card dashboard-metric dashboard-import-metric">
        <span><span class="material-symbols-rounded" aria-hidden="true">file_download</span> IMPORTADOS</span>
        <strong>{{ loading() ? '—' : formatNumber(overview()?.importedWorks ?? 0) }}</strong>
        <small>Manuscritos importados no universo</small>
      </article>
    </div>

    <div class="dashboard-split dashboard-overview-grid">
      <article class="dashboard-card dashboard-recent-card">
        <div class="dashboard-card-heading">
          <div><p class="eyebrow">MANUSCRITO</p><h2>Manuscritos recentes</h2></div>
          <button type="button" class="dashboard-link" (click)="openManuscripts()">Ver manuscritos <span class="material-symbols-rounded" aria-hidden="true">arrow_forward</span></button>
        </div>
        @if (loading()) {
          <div class="dashboard-empty"><span class="material-symbols-rounded material-symbols-spin" aria-hidden="true">progress_activity</span><span>Carregando manuscritos…</span></div>
        } @else if ((overview()?.recentWorks?.length ?? 0) > 0) {
          <div class="dashboard-work-list">
            @for (work of overview()?.recentWorks ?? []; track work.id) {
              <button class="dashboard-work-row" type="button" (click)="openWork(work)">
                <span class="dashboard-work-icon"><span class="material-symbols-rounded" aria-hidden="true">menu_book</span></span>
                <span class="dashboard-work-main">
                  <strong>{{ work.title }}</strong>
                  <small>
                    {{ formatChapterCount(work.chapterCount) }} · {{ formatDate(work.updatedAt) }}
                    @if (work.lastSectionTitle) { · Último: {{ work.lastSectionTitle }} }
                  </small>
                </span>
                @if (work.isImported) { <span class="dashboard-import-badge"><span class="material-symbols-rounded" aria-hidden="true">file_download</span> Importado</span> }
                <span class="dashboard-work-cta">Continuar <span class="material-symbols-rounded" aria-hidden="true">arrow_forward</span></span>
              </button>
            }
          </div>
        } @else {
          <div class="dashboard-empty">
            <span class="dashboard-empty-icon"><span class="material-symbols-rounded" aria-hidden="true">menu_book</span></span>
            <h3>Seu próximo manuscrito começa aqui.</h3>
            <p>Crie uma obra para começar a escrever ou importe um manuscrito existente.</p>
            <button class="btn btn-primary" type="button" (click)="openManuscripts()">Abrir manuscritos</button>
          </div>
        }
      </article>

      <article class="dashboard-card dashboard-activity-card">
        <div class="dashboard-card-heading"><div><p class="eyebrow">SEMANA ATUAL (DOM A SÁB)</p><h2>Atividade de escrita</h2></div><span class="dashboard-activity-total">{{ formatNumber(activityTotal()) }} <small>saldo líquido de palavras</small></span></div>
        <div class="dashboard-chart" role="img" aria-label="Palavras adicionadas ou removidas por dia nos últimos sete dias">
          @for (bar of activityBars(); track bar.date) {
            <div class="dashboard-chart-column" [title]="formatNumber(bar.words) + ' palavras em ' + bar.label">
              <span class="dashboard-chart-value">{{ bar.words ? formatCompactNumber(bar.words) : '' }}</span>
              <div class="dashboard-chart-track"><i [style.height.%]="bar.height" [class.negative]="bar.words < 0"></i></div>
              <small>{{ bar.label }}</small>
            </div>
          }
        </div>
        <div class="dashboard-secondary-stat"><span><span class="material-symbols-rounded" aria-hidden="true">account_tree</span> Conexões registradas</span><strong>{{ loading() ? '—' : formatNumber(overview()?.connections ?? 0) }}</strong></div>
      </article>
    </div>

    @if (!loading() && (overview()?.works ?? 0) === 0) {
      <article class="dashboard-import-callout">
        <span><span class="material-symbols-rounded" aria-hidden="true">file_download</span></span>
        <div><strong>Já tem um manuscrito?</strong><p>Importe DOCX ou PDF pela área de Manuscritos.</p></div>
        <button type="button" class="dashboard-link" (click)="openManuscripts()">Importar manuscrito <span class="material-symbols-rounded" aria-hidden="true">arrow_forward</span></button>
      </article>
    }
  `,
})
export class DashboardPageComponent {
  protected readonly state = inject(AppStateService);
  private readonly http = inject(HttpClient);
  private readonly router = inject(Router);
  protected readonly overview = signal<DashboardOverview | null>(null);
  protected readonly loading = signal(true);
  protected readonly error = signal('');
  private readonly refreshVersion = signal(0);

  protected readonly activityBars = computed<ActivityBar[]>(() => {
    const days = this.overview()?.activity ?? [];
    const max = Math.max(1, ...days.map((item) => Math.abs(item.words)));
    return days.map((item) => {
      const [year, month, date] = item.date.split('-').map(Number);
      const day = new Date(year, month - 1, date, 12);
      return {
        ...item,
        label: new Intl.DateTimeFormat('pt-BR', { weekday: 'short' }).format(day).replace('.', ''),
        height: Math.max(3, Math.round((Math.abs(item.words) / max) * 100)),
      };
    });
  });

  protected readonly activityTotal = computed(() => (this.overview()?.activity ?? []).reduce((total, day) => total + day.words, 0));

  constructor() {
    effect((onCleanup) => {
      const workspaceId = this.state.activeWorkspaceId();
      this.refreshVersion();
      this.overview.set(null);
      this.error.set('');
      if (!workspaceId) {
        this.loading.set(false);
        return;
      }
      this.loading.set(true);
      const request = this.http.get<DashboardOverview>('/api/dashboard/overview').subscribe({
        next: (data) => {
          this.overview.set(data);
          this.loading.set(false);
        },
        error: () => {
          this.error.set('Não foi possível carregar os dados deste espaço de escrita.');
          this.loading.set(false);
        },
      });
      onCleanup(() => request.unsubscribe());
    });
  }

  protected reload(): void {
    this.refreshVersion.update((version) => version + 1);
  }

  protected openWork(work: DashboardWork): void {
    void this.router.navigate(['/manuscritos', work.id], {
      queryParams: work.lastSectionId ? { sectionId: work.lastSectionId } : undefined,
    });
  }
  protected openManuscripts(): void { void this.router.navigate(['/manuscritos']); }
  protected formatNumber(value: number): string { return new Intl.NumberFormat('pt-BR').format(value); }
  protected formatCompactNumber(value: number): string { return new Intl.NumberFormat('pt-BR', { notation: 'compact', maximumFractionDigits: 1 }).format(value); }
  protected formatDate(value: string): string {
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? 'Data indisponível' : new Intl.DateTimeFormat('pt-BR', { day: '2-digit', month: 'short' }).format(date).replace('.', '');
  }
  protected formatChapterCount(count: number): string { return `${count} ${count === 1 ? 'capítulo' : 'capítulos'}`; }
}
