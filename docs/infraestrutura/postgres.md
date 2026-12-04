# PostgreSQL e pgvector

O UC-004 fixa `pgvector/pgvector:0.8.0-pg16`: pgvector 0.8.0 sobre PostgreSQL 16. A extensão `vector` é criada somente no banco lógico `bear_lore_app`.

## Isolamento

- `bear_lore_runtime`, `bear_lore_keycloak` e `bear_lore_litellm` são logins distintos, sem privilégios administrativos.
- Cada login possui seu banco lógico: aplicação, Keycloak e LiteLLM.
- O Postgres participa somente da rede Docker `internal`; não há `ports` publicados.
- Migrations futuras devem usar um papel próprio e não o runtime. Este UC não cria tabelas de domínio nem migrations.

## Operação local

`postgres-data` é persistente. O health check usa `pg_isready` e a configuração não acessa provedores externos.

## Evidência de versão e licença

O projeto pgvector documenta suporte a PostgreSQL 13+ e a imagem `pgvector/pgvector`. A verificação de licença e compatibilidade de produção permanece pendente antes de aprovar o uso comercial definitivo.
