import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { AppStateService } from './app-state.service';

@Component({
  selector: 'app-dashboard-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="dashboard-heading">
      <div>
        <p class="eyebrow">SEU ESPAÇO DE ESCRITA</p>
        <h1>Seu universo começa aqui.</h1>
        <p class="home-copy">Continue escrevendo, organize suas histórias e descubra novas conexões.</p>
      </div>
      <button class="btn btn-primary" type="button" (click)="state.workspaceModalOpen.set(true)">+ Criar workspace</button>
    </div>
    <div class="metrics-grid">
      <article class="metric-card"><span>UNIVERSOS</span><strong>0</strong><small>Espaços literários</small></article>
      <article class="metric-card"><span>OBRAS</span><strong>0</strong><small>Nenhuma em andamento</small></article>
      <article class="metric-card"><span>PALAVRAS ESCRITAS</span><strong>0</strong><small>Comece seu primeiro texto</small></article>
      <article class="metric-card"><span>CURADORIA</span><strong>0</strong><small>Sugestões aguardando análise</small></article>
    </div>
    <div class="dashboard-split">
      <article class="dashboard-card">
        <h2>Continue escrevendo</h2>
        <div class="empty-work">
          <div>✦</div>
          <h3>Seu primeiro capítulo espera por você.</h3>
          <p>Crie um universo e dê início à sua história quando estiver pronto.</p>
        </div>
      </article>
      <article class="dashboard-card">
        <h2>Atividade de escrita</h2>
        <strong class="activity-number">0 <small>palavras</small></strong>
        <div class="activity-chart"><i></i><i></i><i></i><i></i><i></i><i></i><i></i></div>
        <div class="chart-labels"><span>Seg</span><span>Ter</span><span>Qua</span><span>Qui</span><span>Sex</span><span>Sáb</span><span>Dom</span></div>
      </article>
    </div>
    <div class="dashboard-split bottom-row">
      <article class="dashboard-card">
        <h2>Inteligência narrativa</h2>
        <p>A IA ajudará a revelar conexões e sugestões sempre sob sua curadoria.</p>
        <span class="coming-soon">EM BREVE</span>
      </article>
      <article class="dashboard-card">
        <h2>Conta</h2>
        <p>{{ state.user()?.email }}</p>
        <div class="account-status"><span></span> Sessão protegida</div>
      </article>
    </div>
  `,
})
export class DashboardPageComponent {
  protected readonly state = inject(AppStateService);
}
