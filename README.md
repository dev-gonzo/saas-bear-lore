# Bear Lore Desktop

> **Migração em andamento para aplicação 100% Desktop (Electron + Angular):** o projeto está migrando da arquitetura SaaS/Docker (`compose.yaml`) para uma aplicação desktop auto-contida em `desktop/`, sem versão Web, sem login e abrindo diretamente na home logada. Veja o plano completo em [implementacao-desktop-electron.md](implementacao-desktop-electron.md).

## Arquitetura Desktop Alvo
- **Orquestrador (`desktop/`):** Electron gerenciando os processos locais em `127.0.0.1` na faixa dedicada `54640–54649` (com fallback automático para porta dinâmica `127.0.0.1:0`):
  - **PostgreSQL 16 + `pgvector`** portável e encapsulado (`54640`)
  - **`core-api`** Go (`54641`, storage em disco local e migrations embarcadas)
  - **`bff`** Go (`54642`, servindo o `frontend` Angular sem login/OIDC/Redis)
  - **`ai-engine`** Python (`54643`, unificado sem Celery/Redis, com `litellm` embutido)
  - **`ollama`** embutido com toggle de ativação/desativação pelo usuário (`54644`)

## Comandos da Fase 1 (`desktop/`)
```bash
cd desktop
npm install
npm run sync:postgres
npm run smoke:postgres
npm start
```

---

## Histórico — SaaS Bear Lore (em aposentadoria)

## Ordem de execução

Leia [AGENTS.md](AGENTS.md) primeiro. Cada caso é uma especificação, não uma implementação. Dependências são pré-requisitos de conclusão; serviços independentes podem ser preparados em paralelo. Não criar recursos remotos sem autorização.

| ID | Caso de uso | Dependências |
|---|---|---|
| UC-001 | [Governança e repositórios](implementado/001-governanca-e-repositorios.md) | Nenhuma |
| UC-002 | [Contratos e convenções](implementado/002-contratos-e-convencoes.md) | UC-001 |
| UC-003 | [Docker Compose base](implementado/003-docker-compose-base.md) | UC-001, UC-002 |
| UC-004 | [PostgreSQL e pgvector](implementado/004-postgresql-e-pgvector.md) | UC-003 |
| UC-005 | [Redis](implementado/005-redis.md) | UC-003 |
| UC-006 | [SeaweedFS e buckets](implementado/006-seaweedfs-e-buckets.md) | UC-003 |
| UC-007 | [Mailpit local](implementado/007-mailpit-local.md) | UC-003 |
| UC-008 | [Keycloak independente](implementado/008-keycloak-independente.md) | UC-004, UC-007 |
| UC-009 | [LiteLLM Gateway independente](implementado/009-litellm-gateway-independente.md) | UC-003, UC-004 |
| UC-010 | [Core API — bootstrap](implementado/010-core-api-bootstrap.md) | UC-002, UC-004 |
| UC-011 | [BFF — bootstrap](implementado/011-bff-bootstrap.md) | UC-002, UC-003 |
| UC-012 | [AI Engine — bootstrap](implementado/012-ai-engine-bootstrap.md) | UC-002, UC-003 |
| UC-013 | [Worker — bootstrap](implementado/013-worker-bootstrap.md) | UC-005, UC-012 |
| UC-014 | [Frontend — bootstrap](implementado/014-frontend-bootstrap.md) | UC-002, UC-003 |
| UC-015 | [Nginx e roteamento local](implementado/015-nginx-e-roteamento-local.md) | UC-008, UC-011, UC-014 |
| UC-016 | [Integração OIDC e sessões](implementado/016-integracao-oidc-e-sessoes.md) | UC-005, UC-008, UC-011, UC-015 |
| UC-017 | [Integração BFF e Core API](implementado/017-integracao-bff-e-core-api.md) | UC-010, UC-011, UC-016 |
| UC-018 | [Fundação multi-tenant](implementado/018-fundacao-multi-tenant.md) | UC-004, UC-016, UC-017 |
| UC-019 | [Fundação Artifact Management](implementado/019-fundacao-artifact-management.md) | UC-006, UC-010, UC-018 |
| UC-020 | [Quarentena e extração documental](implementado/020-quarentena-e-extracao-documental.md) | UC-019 |
| UC-021 | [Integração AI Engine e Gateway](implementado/021-integracao-ai-engine-e-gateway.md) | UC-009, UC-012 |
| UC-022 | [Integração Core, BFF e AI Engine](implementado/022-integracao-core-bff-e-ai-engine.md) | UC-017, UC-018, UC-019, UC-021 |
| UC-023 | [Integração jobs e callbacks](implementado/023-integracao-jobs-e-callbacks.md) | UC-013, UC-022 |
| UC-024 | [Fundação RAG e pesquisa](implementado/024-fundacao-rag-e-pesquisa.md) | UC-018, UC-019, UC-021, UC-023 |
| UC-025 | [Integração SPA e BFF](implementado/025-integracao-spa-e-bff.md) | UC-014, UC-015, UC-016, UC-022 |
| UC-026 | [Figma e Design System](implementado/026-figma-e-design-system.md) | UC-001, UC-014 |
| UC-027 | [Observabilidade e backups](implementado/027-observabilidade-e-backups.md) | UC-004, UC-005, UC-006, UC-008, UC-023 |
| UC-028 | [CI/CD e configuração DigitalOcean](implementado/028-ci-cd-e-configuracao-digitalocean.md) | UC-001, UC-002, UC-025, UC-027 |
| UC-029 | [Homologação da fundação](implementado/029-homologacao-da-fundacao.md) | UC-020, UC-024, UC-025, UC-026, UC-028 |

## Dependências cíclicas
Keycloak, BFF, Core, AI Engine, worker e gateway nascem independentemente; integrações ocorrem em UC-016 a UC-023. Nginx só é configurado após os serviços públicos existirem; callbacks e clientes OIDC usam endereços reservados antes da integração. Liveness não depende de serviços remotos. Não usar depends_on circular.

## Estado
Documentação inicial. Nenhum serviço, repositório, card ou recurso cloud foi criado ou validado. Versões e ferramentas propostas dependem de aprovação e verificação.

## Governança

As regras de contribuição, a organização proposta dos repositórios e o fluxo de ADRs estão em [docs/governanca](docs/governanca/). Use os templates em `.github/` ao abrir issues e pull requests. Casos de uso concluídos e validados são movidos para `implementado/`, conforme `AGENTS.md`.
