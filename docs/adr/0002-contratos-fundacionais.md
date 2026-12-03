# ADR-0002 — Contratos fundacionais independentes de runtime

**Status:** Aceito  
**Data:** 2026-12-03

## Decisão

O UC-002 versiona OpenAPI 3.1.1 em JSON e JSON Schema Draft 2020-12 para componentes reutilizáveis. Nesta etapa, o OpenAPI expõe somente health checks; SSE e jobs são definidos como schemas e convenções até existirem operações técnicas autorizadas.

## Consequências

Os serviços seguintes devem aderir a estes envelopes, IDs de correlação e regras de tenant. Novos endpoints de domínio exigem extensão contratual compatível ou versão maior, antes da implementação.
