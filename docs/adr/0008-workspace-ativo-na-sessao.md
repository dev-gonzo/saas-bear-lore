# ADR 0008 — Workspace ativo na sessão do BFF

**Status:** Aceita  
**Data:** 2026-12-04

## Contexto

A UC-036 precisa trocar o contexto ativo sem permitir que um ID fornecido pela SPA conceda acesso a workspace alheio.

## Decisão

O BFF recebe `PUT /api/session/workspace` com proteção CSRF, identifica o sujeito pela sessão opaca e envia sujeito e `workspaceId` ao Core com credencial de serviço. O Core valida a associação em `workspace_memberships`. Apenas depois da resposta autorizada, o BFF atualiza `workspaceId` no mesmo registro de sessão Redis, preservando seu TTL.

## Consequências

- Um ID alheio ou inexistente recebe `403`; a sessão mantém o contexto anterior.
- O browser não escolhe `tenantId` e não armazena token OIDC.
- A seleção é persistente durante a sessão, mas não introduz estado de domínio ou nova tabela.
