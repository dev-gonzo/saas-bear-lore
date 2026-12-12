import { Routes } from '@angular/router';
import { DashboardPageComponent } from './dashboard-page.component';
import { ManuscriptsPageComponent } from './manuscripts-page.component';

export const routes: Routes = [
  { path: '', pathMatch: 'full', component: DashboardPageComponent },
  { path: 'manuscritos', component: ManuscriptsPageComponent },
  { path: 'manuscritos/:workId', component: ManuscriptsPageComponent },
  {
    path: 'universo',
    loadComponent: () => import('./universe-section-page.component').then((m) => m.UniverseSectionPageComponent),
    data: { title: 'Visão geral do universo' },
  },
  {
    path: 'conexoes',
    loadComponent: () => import('./universe-section-page.component').then((m) => m.UniverseSectionPageComponent),
    data: { title: 'Conexões' },
  },
  {
    path: 'personagens',
    loadComponent: () => import('./universe-section-page.component').then((m) => m.UniverseSectionPageComponent),
    data: { title: 'Personagens' },
  },
  {
    path: 'locais',
    loadComponent: () => import('./universe-section-page.component').then((m) => m.UniverseSectionPageComponent),
    data: { title: 'Locais' },
  },
  {
    path: 'chat',
    loadComponent: () => import('./universe-section-page.component').then((m) => m.UniverseSectionPageComponent),
    data: { title: 'Chat do universo' },
  },
  {
    path: 'fontes-referencias',
    loadComponent: () => import('./universe-section-page.component').then((m) => m.UniverseSectionPageComponent),
    data: { title: 'Fontes e Referências' },
  },
  {
    path: 'configuracoes',
    loadComponent: () => import('./settings-page.component').then((m) => m.SettingsPageComponent),
  },
  { path: '**', redirectTo: '' },
];
