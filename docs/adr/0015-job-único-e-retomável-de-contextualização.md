# ADR 0015 — Job único de contextualização por obra

## Estado

Aceita.

## Contexto

O job de contextualização é persistido na Core API e executado em background. Solicitações repetidas ou concorrentes podiam criar mais de um job para a mesma obra. Reprocessamentos concorrentes podiam apagar índices derivados enquanto um worker ainda os reconstruía.

## Decisão

- Cada obra pode ter no máximo um job em `QUEUED` ou `RUNNING`, independentemente de a solicitação cobrir um capítulo ou a obra inteira.
- A Core API serializa novas solicitações por workspace e obra, devolve o job ativo existente e não limpa índices quando reutiliza esse job.
- Um índice único parcial no PostgreSQL reforça a regra contra corridas entre requisições concorrentes.
- Jobs ativos duplicados já existentes são reduzidos ao mais recente durante a migration; os demais ficam `CANCELLED`.

## Consequências

- Uma solicitação repetida para a mesma obra recebe o ID e o estado do job em curso, sem enfileirar outro nem limpar os dados derivados.
- Para iniciar novo processamento, o job anterior precisa deixar `QUEUED` ou `RUNNING`.
- O índice único parcial protege também contra concorrência entre instâncias da Core API; a chave consultada é workspace + obra, e cobre solicitações por capítulo e por obra inteira.
