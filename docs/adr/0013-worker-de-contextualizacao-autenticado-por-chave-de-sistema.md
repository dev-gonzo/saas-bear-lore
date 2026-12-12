# ADR 0013 — Worker de contextualização autenticado por chave de sistema

**Status:** Aceita  
**Data:** 2026-12-08

## Contexto

O job de contextualização já recebe um ID durável criado pela Core API, mas o worker também recebia obra, workspace e subject, obtinha um token OIDC e repetia esses dados nos callbacks. Além disso, limites globais e específicos do Celery podiam encerrar obras longas.

## Decisão

- O AI Engine enfileira somente o ID do job. O worker consulta job, workspace, obra, capítulos e sinalizador de reprocessamento a partir desse ID na Core API.
- O worker usa uma chave de sistema dedicada, compartilhada via configuração local/segredo de ambiente, apenas nos endpoints internos de contextualização. A Core compara o segredo em tempo constante e deriva o escopo dos dados persistidos.
- Criação, consulta e cancelamento pelo BFF/Core continuam autenticados pelo usuário e verificam RBAC. A chave do worker não substitui essa autorização.
- A Core valida que cada capítulo enviado pertence à obra/workspace do job antes de persistir o resultado.
- O Celery não aplica limites globais suaves ou forçados de duração, e as chamadas de interpretação por modelo no job não têm teto de duração. Cada job segue até concluir, falhar por erro operacional ou ser cancelado. Falhas de serviço são tentadas novamente uma vez e, na tentativa final, o Core registra `FAILED` com a mensagem operacional.

## Consequências

- Jobs longos não são interrompidos por um relógio global do worker; progresso durável, cancelamento e recuperação após reinício continuam dependendo da Core, Redis/Celery e da política de ack/retry.
- A chave deve ter pelo menos 32 caracteres aleatórios, permanecer fora do Git e ser rotacionada em Core e worker conjuntamente.
- Outros tipos de tarefa Celery também deixam de ter limite global; tarefas que precisarem de teto devem definir seu próprio limite após decisão específica.
- A configuração de `max_retries` no decorador da tarefa precisa acompanhar `retry_kwargs`; caso contrário, a tentativa final pode falhar sem atualizar o estado durável do job.
- A interpretação narrativa, classificação de chunks e resolução de identidades usam prompts e contratos versionados descritos na ADR 0014; candidatos passam por staging antes de alcançar os catálogos canônicos.

## Verificações executadas

- `go build ./...` em `core-api`: aprovado.
- `python -m compileall -q app` em `ai-engine`: aprovado.
- `docker compose config --quiet`: aprovado.
- Core API, AI Engine e worker reconstruídos e iniciados saudáveis no Compose `bear-lore`.
- `npm test -- --grep "Manuscritos:"` em `e2e`: 1 teste aprovado em 1,6 minuto. O cenário valida contextualização de capítulo e obra, job em background, progresso e conversa sobre o manuscrito; nenhum provedor pago foi usado.
- A primeira execução expirou no teto antigo de 45 segundos do próprio teste. Após ampliar a espera do E2E para acompanhar o fluxo assíncrono, a regressão passou. O worker concluiu o job registrado nos logs em aproximadamente 46 segundos.
- Em 2026-12-08, `go build ./...`, `python -m compileall -q app`, `npm run build` e `docker compose config --quiet` foram aprovados; duas rodadas completas de Playwright passaram com 48/48 cada.
