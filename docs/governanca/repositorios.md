# Organização de repositórios

Este repositório (`saas-bear-lore`) mantém, nesta etapa, as especificações, o backlog e a governança comum. A separação abaixo é a arquitetura de repositórios proposta; a criação dos demais repositórios depende de autorização explícita.

| Repositório proposto | Responsabilidade |
|---|---|
| `bear-lore-frontend` | SPA Angular |
| `bear-lore-bff` | BFF Go e sessões |
| `bear-lore-core-api` | domínio, autorização e persistência |
| `bear-lore-ai-engine` | FastAPI, skills e worker Celery |
| `bear-lore-infrastructure` | Compose, Nginx, Keycloak, LiteLLM e operações |
| `bear-lore-contracts` | OpenAPI e JSON Schema versionados |
| `bear-lore-specifications` | casos de uso, ADRs e backlog |

## Branches e pull requests

- `main` é a linha protegida de integração.
- Cada caso usa uma branch `uc/UC-XXX-descricao-curta`.
- Toda alteração chega a `main` por pull request com o template preenchido, critérios de aceite e evidências reais.
- O merge requer revisão humana e checks obrigatórios quando forem configurados.

## GitHub Projects

O quadro proposto possui os campos: `ID`, `Título`, `Épico`, `Release`, `Dependências`, `Estado`, `Repositório`, `Issue`, `PR`, `ADR` e `Evidências`. Estados sugeridos: `Especificado`, `Pronto`, `Em andamento`, `Em revisão`, `Bloqueado` e `Implementado`.

## Permissões

Aplicar menor privilégio: leitura para colaboradores, escrita via pull request, administração apenas para responsáveis técnicos. Tokens, chaves e credenciais não são versionados nem registrados em issues, PRs ou logs.
