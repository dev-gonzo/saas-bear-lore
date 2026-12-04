# ADR 0007 — Listagem de workspaces pelo sujeito da sessão

**Status:** Aceita  
**Data:** 2026-12-04

## Contexto

A UC-035 deve listar somente associações ativas do usuário autenticado, sem receber identificadores de workspace controlados pelo navegador.

## Decisão

O BFF expõe `GET /api/workspaces` autenticado pela sessão server-side. Ele obtém o sujeito da sessão e o encaminha ao Core usando sua credencial de serviço. O Core busca apenas linhas existentes de `workspace_memberships` daquele sujeito; nesta fundação, a associação ativa é a linha de membership existente (não há estado de revogação nesta UC). A resposta devolve `id`, `name`, `role` e `version`.

O seletor da SPA exibe a listagem, mas não muda o workspace ativo: essa responsabilidade pertence à UC-036.

## Consequências

- Um cliente não consegue ampliar a consulta ao informar um ID de tenant ou workspace.
- Uma futura revogação deverá remover a membership ou introduzir um estado ativo antes de alterar a semântica desta operação.
- A operação ainda não é paginada; paginação compatível será adicionada quando o volume de workspaces exigir esse limite explícito no contrato.
