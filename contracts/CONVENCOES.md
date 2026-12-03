# Convenções de comunicação

## HTTP e correlação

- APIs são versionadas por contrato; o caminho público versionado será definido no primeiro endpoint de negócio.
- Toda requisição aceita `X-Request-ID` no formato UUID. Se ausente ou inválido, o serviço cria um UUID e o devolve na resposta.
- Respostas JSON usam `application/json; charset=utf-8`; payloads possuem limite definido pela operação.
- Erros usam `application/problem+json` e o schema `schemas/error.schema.json`.

## Identidade, autorização e tenant

- O navegador autentica no BFF por sessão server-side. Tokens OIDC nunca são expostos à SPA nem enviados ao localStorage.
- Serviços internos usam credenciais próprias, audience e escopos explícitos. O Core revalida a autorização.
- `tenantId` decorre do contexto autorizado. O browser não o escolhe por header, corpo ou query string.
- Um header interno `X-Bear-Lore-Tenant-Id` só pode ser encaminhado por serviço autenticado; o Core deve compará-lo ao contexto autorizado e negar divergências.

## Health

- `live` verifica apenas que o processo está vivo e não depende de serviços remotos.
- `ready` verifica dependências necessárias ao tráfego daquele serviço, sem chamadas pagas.
- Health não revela segredos, tokens, URLs assinadas, dados de tenant ou detalhes de infraestrutura.

## SSE

- Eventos usam `text/event-stream`, `id`, `event` e `data` JSON conforme `sse-event.schema.json`.
- Clientes reconectam usando `Last-Event-ID`; o servidor pode emitir evento `reset` se não puder retomar o histórico.
- Cancelamento usa a desconexão HTTP e deve interromper trabalho cancelável de forma cooperativa.

## Jobs e callbacks

- Cada job tem `jobId`, `correlationId`, `tenantId` autorizado e `idempotencyKey`.
- O Core mantém o estado durável. Redis e o broker não são fonte oficial.
- Callbacks são autenticados, têm timeout e retry limitado; repetir a mesma chave não pode repetir o efeito.
- O payload não contém conteúdo privado desnecessário, tokens ou URLs assinadas.
