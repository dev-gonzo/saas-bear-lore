# ADR 0021 — Trechos de chunks na consolidação narrativa

## Estado

Aceita.

## Contexto

A consolidação da obra recebia apenas os registros JSON extraídos por capítulo. O modelo tinha pouca passagem narrativa para reconciliar identidades ambíguas, aliases, eventos e relações, o que também podia levar a respostas incompatíveis com o schema.

## Decisão

- A Core API fornece à consolidação chunks não integrais associados a entidades, eventos e relações de cada capítulo, preservando metadados estruturados de vínculo.
- A entrada enviada ao LLM inclui até um trecho relevante por identificador, limitado a 900 caracteres no prompt; o trecho é selecionado pelos IDs/nomes já ligados ao chunk ou por evidência literal.
- Para objetos e veículos, o prompt orienta comparar referências abreviadas e possessivas entre capítulos (por exemplo, modelo/marca e expressões como “o carro de Miller”), consolidando somente quando os chunks sustentarem continuidade do mesmo item.
- Não enviar o chunk CHAPTER integral na consolidação. A análise capítulo a capítulo, os chunks persistidos e os embeddings não são recalculados nem alterados por esta etapa.
- Exigir no prompt um JSON Schema explícito, as três coleções de topo obrigatórias e regras estritas para IDs, evidências literais, tipos e instruções dentro do manuscrito como conteúdo não confiável.
- Se a primeira resposta não puder ser validada como o schema, fazer uma única chamada de correção com o schema, os erros de validação e a entrada original; falhar com diagnóstico estrutural seguro se a correção também for inválida.

## Consequências

- O modelo recebe contexto narrativo específico para distinguir referências entre capítulos.
- Cada registro consolidado continua ancorado em evidência e pode herdar aparições dos resultados por capítulo já persistidos.
- A entrada da consolidação aumenta conforme o número de identificadores e chunks relevantes, mas cada contribuição de chunk é limitada.

## Validação

- Executado: `go build ./...` na Core API; análise sintática AST do módulo Python; `docker compose config --quiet`; imagens Core API/worker construídas; Core API healthy; worker respondeu `pong` ao Celery após reinício.
- Executado: dois jobs órfãos sem tarefa Celery ativa foram cancelados com autorização do usuário antes de recriar os serviços.
- Executado: build Angular; frontend healthy após recriação.
- Não executados: testes ou inferências pagas.
