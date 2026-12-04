# Matriz de regressão funcional

| UCs | Validação | Arquivo / Evidência | Estado |
|---|---|---|---|
| UC-001–UC-009, UC-012–UC-013, UC-025–UC-029 | Governança, contratos, Compose base, Postgres/pgvector, Redis, SeaweedFS, Mailpit, Keycloak, LiteLLM, AI Engine, Worker, SPA/BFF, Figma/Design System, Observabilidade, CI/CD e Homologação | `docs/evidencias/UC-022.md`–`UC-029.md`, `.github/workflows/ci.yml` (`contracts`, `services`, `e2e-smoke`) | Validação técnica / CI |
| UC-010, UC-011, UC-014, UC-015 | Health público via Nginx e carregamento da SPA | `tests/infra/health.spec.ts`, `tests/api/session-protection.spec.ts` | Executável |
| UC-016, UC-030 | Login OIDC, perfil, sessão ausente e CSRF | `tests/ui/oidc-login.spec.ts`, `tests/api/session-protection.spec.ts` | Executável |
| UC-017, UC-021, UC-022 | Contexto técnico Core (`GET /api/technical/core-context`) e mock de IA determinístico via BFF (REST `POST /api/technical/ai/mock` e SSE `GET /api/technical/ai/mock-events`), sessão e CSRF | `tests/api/technical-foundation.spec.ts` | Executável |
| UC-018 | Isolamento multi-tenant entre contas A e B (workspaces e universos) | `tests/api/workspace-selection.spec.ts`, `tests/api/workspace-members.spec.ts`, `tests/api/technical-foundation.spec.ts` | Executável |
| UC-019, UC-020, UC-023, UC-024 | Artefatos, quarentena/extração, callback interno de jobs e fundação RAG (sem rotas públicas no BFF nesta fase de fundação) | `docs/evidencias/UC-023.md`, `docs/evidencias/UC-024.md`, `core-api/migrations/003_technical_jobs.sql`, `004_rag_foundation.sql` | Validação técnica interna (sem rota BFF exposta) |
| UC-031 | Logout protegido por CSRF invalida a sessão | `tests/ui/logout.spec.ts` | Executável |
| UC-032 | Cadastro de conta via `/auth/register`, verificação de e-mail no Mailpit e rejeição de duplicidade | `tests/ui/account-lifecycle.spec.ts` | Executável |
| UC-033 | Recuperação de senha via `/auth/recover` + Mailpit, rejeição de token inválido e login com nova senha | `tests/ui/account-lifecycle.spec.ts` | Executável |
| UC-034, UC-035, UC-036, UC-037 | Criação, listagem, seleção e renomeação de workspace sintético | `tests/api/workspace-universes.spec.ts`, `tests/api/workspace-list.spec.ts`, `tests/api/workspace-selection.spec.ts` | Executável |
| UC-038, UC-039, UC-040, UC-041, UC-042, UC-043 | Convite (token via API, sem envio de e-mail pelo Core/BFF), aceite com validação de e-mail e uso único, listagem de membros, alteração de papel (`VIEWER`/`EDITOR`/`OWNER`), validação de permissões efetivas e revogação entre contas A e B | `tests/api/workspace-members.spec.ts` | Executável |
| UC-044 | Navegação exibe workspace ativo, papel do membro e seção selecionada | `tests/ui/workspace-navigation.spec.ts` | Executável |
| UC-045, UC-046 | Idioma e tema persistem; menu da conta mantém contraste no claro | `tests/ui/preferences.spec.ts`, `tests/ui/oidc-login.spec.ts` | Executável |
| UC-047, UC-048 | Criação, listagem e isolamento de universo no workspace ativo | `tests/api/workspace-universes.spec.ts`, `tests/api/technical-foundation.spec.ts` | Executável |

## Política de dados e execução

- Todas as jornadas utilizam contas sintéticas (conta A do `.env` e conta B criada dinamicamente via `/auth/register` + Mailpit), identificadores únicos por execução e modo mock determinístico de IA (`bear-lore-mock`).
- Nenhum dado de produção ou chamada paga de IA é utilizado.
