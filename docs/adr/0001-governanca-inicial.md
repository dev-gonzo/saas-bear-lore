# ADR-0001 — Governança inicial do Bear Lore

**Status:** Aceito  
**Data:** 2026-12-03

## Contexto

O projeto começa como uma base documental, sem serviços implementados e sem recursos cloud contratados. É necessário manter rastreabilidade entre casos de uso, decisões e futuras alterações.

## Decisão

Usar `main` como linha de integração, branches por caso de uso, templates versionados para issues e pull requests, e este diretório para ADRs. O repositório atual armazena a especificação e a governança inicial; os sete repositórios de implementação continuam somente propostos até autorização explícita.

## Consequências

Cada entrega deve referenciar o caso de uso correspondente, registrar decisões divergentes em ADR e apresentar evidências de validação. Um caso só sai de `use-cases/` para `implementado/` após conclusão e validação reais.
