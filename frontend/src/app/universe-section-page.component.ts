import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { ActivatedRoute } from '@angular/router';

@Component({
  selector: 'app-universe-section-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="dashboard-heading">
      <div>
        <p class="eyebrow">UNIVERSO</p>
        <h1>{{ title }}</h1>
        <p class="home-copy">Esta área será organizada em torno do Universo selecionado.</p>
      </div>
    </div>
    <article class="dashboard-card universe-page-placeholder" role="status">
      <span class="coming-soon">EM DESENVOLVIMENTO</span>
      <h2>{{ title }}</h2>
      <p>Esta seção ainda não está disponível. O conteúdo será desenvolvido para o contexto local do seu Universo.</p>
    </article>
  `,
})
export class UniverseSectionPageComponent {
  private readonly route = inject(ActivatedRoute);
  protected readonly title = String(this.route.snapshot.data['title'] || 'Universo');
}
