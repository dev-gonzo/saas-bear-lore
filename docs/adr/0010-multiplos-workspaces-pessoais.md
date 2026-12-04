# ADR 0010 — Múltiplos workspaces pessoais por usuário

**Status:** Aceita  
**Data:** 2026-12-04

## Decisão

Um usuário pode criar múltiplos workspaces pessoais. A migration `006_multiple_personal_workspaces.sql` remove o índice único por proprietário e substitui a função transacional de criação para sempre criar um tenant, workspace e membership `OWNER` novos.

## Consequências

- `POST /api/workspaces/personal` deixa de ser idempotente por sujeito; cada solicitação válida cria um workspace novo.
- A SPA mantém a ação de criar visível e torna o workspace recém-criado o contexto ativo da sessão.
- A listagem e a seleção existentes passam a operar sobre múltiplos workspaces.
