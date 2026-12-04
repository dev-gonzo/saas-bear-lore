import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { RouterOutlet } from '@angular/router';

@Component({
  selector: 'app-root',
  imports: [RouterOutlet],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <main class="app-shell container py-5">
      <p class="text-uppercase text-body-secondary fw-semibold mb-2">Bear Lore</p>
      <h1 class="display-6 mb-3">Fundação do produto</h1>
      <p class="lead mb-4">Shell técnico da SPA. As telas e fluxos de domínio serão adicionados nos casos de uso próprios.</p>
      <section class="card shadow-sm" aria-label="Status da fundação">
        <div class="card-body">
          <h2 class="h5">Frontend ativo</h2>
          <p class="mb-0">Modo: <strong>{{ mode() }}</strong></p>
        </div>
      </section>
    </main>
    <router-outlet />
  `,
})
export class App {
  protected readonly mode = signal('bootstrap');
}
