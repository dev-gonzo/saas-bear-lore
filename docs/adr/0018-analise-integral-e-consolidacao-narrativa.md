# ADR 0018 — Análise integral por capítulo e consolidação narrativa

## Estado

Aceita.

## Contexto

A extração anterior combinava candidatos obtidos por heurísticas de capitalização com geração e validação em chamadas distintas. Isso promovia nomes ambíguos a personagens e dividia a interpretação de um capítulo. A consolidação global também agregava nós por nome literal, sem reconciliação de aliases ou evidências entre capítulos.

## Decisão

- Enviar o texto integral de cada capítulo em uma chamada ao LLM, com o schema narrativo de estrutura, entidades, eventos e relacionamentos definido pelo produto.
- Exigir evidência literal e confiança de 0 a 1; validar localmente que nomes e evidências aparecem no texto, que IDs são únicos no resultado, e que referências apontam para IDs fornecidos. Não usar heurísticas lexicais para descobrir ou classificar entidades nesse fluxo.
- Persistir estrutura e dados narrativos por capítulo na Core API. O LLM retorna IDs locais; a Core mantém os IDs persistidos para entidades e eventos canônicos.
- Depois dos capítulos, enviar os resultados estruturados e suas evidências a um prompt separado para consolidar aliases, entidades, eventos e relacionamentos da obra. Em caso de dúvida sobre identidade, manter os registros separados.
- Expor o resultado consolidado nas respostas de contexto e grafo da obra, com evidências e capítulos de origem.
- Manter intacta a segmentação já usada para chunks e embeddings. O resultado narrativo consolidado não recria chunks nem vetores.
- Gerar embeddings com `nomic-embed-text:v1.5` pelo Ollama local mesmo em `AI_ENGINE_MODE=live`. `AI_ENGINE_EMBEDDING_PROVIDER=openrouter` é uma opção explícita para quem decidir usar o provedor remoto.

## Consequências

- Cada capítulo tem uma chamada de extração narrativa e o job da obra tem uma chamada adicional de consolidação. A consolidação fica visível como etapa do job.
- Falha no LLM de consolidação deixa o job `FAILED`; os capítulos já salvos e seus chunks/vetores permanecem disponíveis para retomada.
- A consolidação é um snapshot separado da extração por capítulo; não altera silenciosamente os fatos/evidências originais nem os IDs canônicos já persistidos.
- Embeddings locais permanecem em 768 dimensões; os vetores remotos legados continuam compatíveis com a tabela de dimensões variáveis.

## Validação

- Executado: `go build ./...` da Core API; análise sintática AST dos módulos Python alterados; `docker compose config --quiet`; migration 037 aplicada a `bear_lore_app`; imagens Core API, AI Engine e worker reconstruídas; Core API e AI Engine saudáveis; worker respondeu `pong` ao Celery; Ollama confirmou `nomic-embed-text:v1.5` com 768 dimensões.
- Não executados: testes, conforme proibição do `AGENTS.md`; nenhuma chamada de inferência foi feita durante a implementação.
