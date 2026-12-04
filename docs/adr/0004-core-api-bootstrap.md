# ADR-0004 — Bootstrap do Core API em Go

**Status:** Aceito  
**Data:** 2026-12-03

## Decisão

Criar o Core API como módulo Go independente, com `pgx` fixado em `v5.7.2`, pool PostgreSQL e handlers HTTP técnicos. O serviço permanece apenas na rede `internal` do Compose e será publicado por Nginx somente no UC-015.

Os endpoints iniciais são `GET /health/live` e `GET /health/ready`. O primeiro não acessa dependências; o segundo usa `PingContext` no pool PostgreSQL. Ambos retornam o contrato de health e propagam ou emitem `X-Request-ID` válido.

## Consequências

Não há CRUD, migrations de negócio, autorização, tenant ou regras literárias neste caso. As migrations vazias somente reservam a estrutura para casos posteriores. O modo de desenvolvimento usa `docker compose watch core-api`, com reinício após sincronizar mudanças locais.
