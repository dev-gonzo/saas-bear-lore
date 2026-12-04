# ADR 0011 — Política RBAC de workspace

**Status:** Aceita  
**Data:** 2026-12-04

## Decisão

Workspaces usam os papéis `OWNER`, `EDITOR`, `REVIEWER` e `VIEWER`. A matriz interna estabelece seleção e leitura para todos; escrita de conteúdo para `OWNER` e `EDITOR`; revisão para `OWNER`, `EDITOR` e `REVIEWER`; e renomeação/gestão de membros somente para `OWNER`.

O Core aplica a capacidade diretamente na consulta de atualização e rejeita papel sem `workspace.rename`, mesmo com sessão válida no BFF.

## Consequências

- A migration `007_workspace_roles.sql` expande o conjunto permitido de papéis sem alterar memberships existentes.
- Convites e gestão de membros continuam em casos de uso posteriores; esta UC define e aplica a política, não concede memberships pela interface.
