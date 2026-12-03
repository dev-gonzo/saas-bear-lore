# ADR-0003 — Um único projeto Docker Compose local

**Status:** Aceito  
**Data:** 2026-12-03

## Decisão

Adotar `compose.yaml` com `name: bear-lore`, redes `edge` e `internal`, e volumes nomeados por serviço. O arquivo começa sem serviços: cada caso de uso de infraestrutura acrescenta somente seu serviço e suas dependências explícitas.

## Consequências

Não haverá containers monolíticos, projetos Compose paralelos ou portas de dados internas expostas por padrão. Os scripts de bootstrap e shutdown operam sempre o mesmo projeto.
