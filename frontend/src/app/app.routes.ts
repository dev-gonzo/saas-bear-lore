import { Routes } from '@angular/router';
import { DashboardPageComponent } from './dashboard-page.component';
import { ManuscriptsPageComponent } from './manuscripts-page.component';

export const routes: Routes = [
  { path: '', pathMatch: 'full', component: DashboardPageComponent },
  { path: 'manuscritos', component: ManuscriptsPageComponent },
  { path: 'manuscritos/:workId', component: ManuscriptsPageComponent },
  { path: '**', redirectTo: '' },
];
