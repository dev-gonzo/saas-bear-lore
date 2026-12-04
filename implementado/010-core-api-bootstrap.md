# UC-010 — Core API — bootstrap

**Dependências:** UC-002, UC-004

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo

Criar projeto Go, configuração por ambiente, build, hot reload, health/live e ready, pool PostgreSQL e migrations vazias de negócio; estrutura modular e logs sem dados privados.

## Resultado implementado

- Módulo Go em `core-api/`, com `pgx` fixado em lockfile.
- Configuração exclusivamente por ambiente, sem registrar URL de banco ou credenciais em logs.
- Pool PostgreSQL validado no boot; liveness independente e readiness com timeout de dois segundos.
- Logs JSON com método, caminho, status e correlação; sem corpo, segredo ou dados privados.
- Serviço interno no Compose, sem porta publicada, com suporte a `docker compose watch core-api`.
- Diretório de migrations reservado e vazio, sem CRUD de domínio.

## Critérios de aceite verificados

Compila, responde aos dois health checks e valida a conexão com PostgreSQL. Não há CRUD de domínio.

## Evidências e decisões

Ver [evidência](../docs/evidencias/UC-010.md) e [ADR-0004](../docs/adr/0004-core-api-bootstrap.md).
