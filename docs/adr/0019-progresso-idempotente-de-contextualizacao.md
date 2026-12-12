# ADR 0019 — Progresso idempotente de contextualização

## Estado

Aceita.

## Contexto

O worker usa `acks_late`, então uma tarefa interrompida por restart pode ser entregue novamente. O callback antigo incrementava contadores em toda entrega, inclusive para capítulos já processados, e a Core reutilizava indefinidamente jobs `RUNNING` sem atividade.

## Decisão

- Registrar um resultado único por par job/capítulo, com hash e outcome `UPDATED` ou `SKIPPED`.
- Responder callbacks repetidos com sucesso idempotente e calcular os contadores pelos resultados únicos persistidos, nunca por incremento cego.
- Ao solicitar contextualização, encerrar como `FAILED` jobs `QUEUED`/`RUNNING` sem atualização por 20 minutos; a janela excede o timeout de inferência de 10 minutos.
- Cancelar jobs sem worker ativo que tenham contador acima do total, sem apagar os resultados de capítulo já persistidos.

## Consequências

- O progresso não ultrapassa o total por redelivery de mensagens Celery.
- Uma tarefa abandonada não bloqueia novas solicitações depois da janela de 20 minutos.
- Jobs criados antes da migration 038 não têm histórico idempotente de resultados; devem terminar ou ser encerrados como stale/cancelados antes de iniciar uma nova execução.

## Validação

- Executado: `go build ./...`; migration 038 aplicada; Core API reconstruída e saudável; worker sem tarefa ativa após cancelamento do job duplicado; `npm run build` do frontend passou.
- Não executados: testes, conforme política do `AGENTS.md`; nenhuma chamada de inferência foi feita para validar esta correção.
