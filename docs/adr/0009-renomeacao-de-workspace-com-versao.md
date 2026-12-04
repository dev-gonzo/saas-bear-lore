# ADR 0009 — Renomeação de workspace com versão esperada

**Status:** Aceita  
**Data:** 2026-12-04

## Contexto

A UC-037 altera apenas o nome e deve impedir sobrescrita silenciosa em edição concorrente.

## Decisão

`PATCH /api/workspaces/{id}` recebe `name` e `expectedVersion`, com CSRF. O BFF encaminha o sujeito autenticado ao Core. O Core permite a mudança somente se o sujeito for o proprietário e se a versão persistida corresponder à esperada; a mesma atualização incrementa `version` e retorna o novo estado.

## Consequências

- Sem propriedade, a resposta é `403` sem revelar workspace de outro sujeito.
- Com versão antiga, a resposta é `409` e o nome existente é preservado.
- Não foi identificado layout Figma específico para este fluxo; foi usado o modal acessível já estabelecido pela SPA.
