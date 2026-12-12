# Embeddings de manuscritos

Embeddings usam `nomic-embed-text:v1.5` no Ollama local (768 dimensões) por padrão, inclusive com `AI_ENGINE_MODE=live`; texto de capítulos e consultas não é enviado à OpenRouter para gerar vetores. `AI_ENGINE_EMBEDDING_PROVIDER=openrouter` opta explicitamente pelo deployment `openrouter-embeddings` e pelo modelo `nvidia/nemotron-3.5-embed-8b:free` (4096 dimensões). O provedor local usa prefixos `search_document:` e `search_query:`.

O worker gera embeddings em lotes e a Core API grava cada vetor junto do modelo, dimensão e hash do conteúdo. A migration `036_openrouter_embedding_dimensions.sql` permite manter modelos/dimensões distintos na mesma tabela. Como o modelo remoto retorna 4096 dimensões, a coluna usa `vector` sem typmod e a migration remove o índice HNSW incompatível; a busca vetorial continua exata, filtrada pelo workspace, obra, modelo e dimensão.

Para selecionar o modelo remoto de geração, preencha `OPENROUTER_API_KEY` no `.env`. O LiteLLM usa `OPENROUTER_CHAT_MODEL` para contextualização e chat, com `openrouter/meta/muse-ember-1.1:free` como padrão. Não há fallback para outro modelo. `AI_ENGINE_MODE=live` encaminha conteúdo narrativo ao OpenRouter; embeddings continuam locais por padrão. Para enviar embeddings à OpenRouter, configure também `AI_ENGINE_EMBEDDING_PROVIDER=openrouter`.

Em modo live, capítulos e perguntas enviados ao modelo de geração passam pelo LiteLLM e OpenRouter. Os vetores continuam locais por padrão. Os modelos `:free` podem impor limites de uso e disponibilidade.
