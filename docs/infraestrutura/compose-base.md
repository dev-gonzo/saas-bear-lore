# Compose local — base

O projeto Compose é único e se chama `bear-lore`. Nesta etapa o arquivo apenas reserva a topologia; serviços serão introduzidos nos respectivos casos de uso, sem criar projetos Compose separados.

## Redes

| Rede | Uso | Acesso externo |
|---|---|---|
| `edge` | Proxy e serviços que recebem tráfego local público | Somente por portas publicadas pelo proxy/identidade |
| `internal` | Banco, cache, filas e comunicação privada entre serviços | Nenhum; rede Docker marcada como interna |

## Portas e endereços

| Endpoint público local reservado | Finalidade |
|---|---|
| `http://localhost:8080` | Origem única da aplicação (SPA e BFF, posteriormente Nginx) |
| `http://localhost:8081` | Identidade/OIDC local |

PostgreSQL, Redis, SeaweedFS, LiteLLM, Core API, AI Engine e worker não publicarão portas por padrão. Serviços internos devem ser resolvidos pelo DNS do Docker, nunca por `localhost` no navegador.

## Dados, health e logs

- Cada serviço posterior usa volume nomeado próprio e health check explícito.
- `live` não consulta dependências externas; `ready` não pode acionar IA paga.
- Logs seguem para stdout/stderr, estruturados quando o serviço suportar, sem segredos, tokens, texto privado ou URLs assinadas.
- `scripts/bootstrap.ps1` cria `.env` se necessário e valida o Compose, sem iniciar containers.
- `scripts/shutdown.ps1` encerra o projeto; `-RemoveVolumes` exige intenção explícita e remove volumes persistentes.
