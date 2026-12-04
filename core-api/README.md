# Core API

Bootstrap técnico do serviço proprietário dos dados e regras de domínio. Este estágio não contém endpoints de domínio, migrations de negócio, autorização ou dados de usuário.

## Executar localmente

1. Copie `.env.example` para `.env` na raiz e preencha valores locais.
2. Inicie o PostgreSQL: `docker compose up -d postgres`.
3. Exporte `CORE_API_DATABASE_URL` com a URL do banco `bear_lore_app` e execute `go run ./cmd/core-api` nesta pasta.

No Compose, o serviço usa `postgres` pela rede interna e não publica porta. Para desenvolvimento com reinício após alterações, use `docker compose watch core-api`.

## Endpoints técnicos

- `GET /health/live`: não consulta dependências.
- `GET /health/ready`: valida o pool PostgreSQL sem divulgar detalhes internos.

Os endpoints obedecem aos contratos em `../contracts`; `X-Request-ID` é validado ou emitido como UUID e retornado na resposta.
