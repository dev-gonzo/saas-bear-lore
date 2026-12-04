# ADR-0005 — Serviços bootstrap independentes

**Status:** Aceito  
**Data:** 2026-12-03

## Decisão

O BFF, AI Engine, Worker e Frontend são inicializados como processos independentes no mesmo projeto Compose. Seus health checks não exigem integrações que pertencem a casos posteriores: BFF não chama Core/Keycloak, AI Engine usa modo mock e Frontend não acessa APIs diretamente.

## Consequências

O Worker usa Redis autenticado, fila técnica própria, timeout, retry limitado e uma tarefa sem efeito de domínio. O Angular 20 foi escolhido por ser compatível com o runtime Node local; CoreUI Free compatível foi fixado em versão 5.5.0. O roteamento público fica para UC-015.
