# ADR 0017 — Modelos OpenRouter para contextualização e embeddings

## Estado

Aceita para modelos de geração; a decisão de embeddings foi substituída pela ADR 0018.

## Contexto

O modelo local de 4B atingiu o timeout de 120 segundos ao interpretar um capítulo extenso. O usuário selecionou dois modelos gratuitos da OpenRouter para LLM, com um terceiro como fallback, e `nvidia/nemotron-3.5-embed-8b:free` para embeddings. Este último retorna vetores de 4096 dimensões, enquanto o schema anterior fixava 768 e usava HNSW.

## Decisão

- Configurar no LiteLLM o modelo principal `google/gemma-4-26b-a4b-it:free` e o fallback `meta/muse-ember-1.1:free` para contextualização e chat. O LiteLLM tenta o fallback quando o deployment primário falha.
- Na configuração original, embeddings foram direcionados a `nvidia/nemotron-3.5-embed-8b:free`; a ADR 0018 substitui essa escolha por embeddings locais padrão.
- Ler a chave em `OPENROUTER_API_KEY`; encaminhar `HTTP-Referer` e `X-Title` por `OR_SITE_URL` e `OR_APP_NAME`. Nenhuma chave é versionada.
- Manter `AI_ENGINE_MODE=mock` como padrão. Somente `AI_ENGINE_MODE=live` usa os deployments OpenRouter; o modo local segue com Ollama e vetores de 768 dimensões.
- Permitir dimensões variáveis na tabela de embeddings e validar `dimensions = vector_dims(embedding)`. Preservar vetores existentes de 768 dimensões e gravar os de 4096 com identidade de modelo distinta.
- Remover o HNSW da tabela. Com 4096 dimensões não é possível criar o índice HNSW `vector` atual sem redução; neste momento a busca semântica usa distância exata e filtros de modelo/escopo.
- Manter o limite de 600 segundos para inferência de contextualização.
- Espaçar globalmente as chamadas em modo live usando Redis, compartilhado por AI Engine e worker. O padrão de 3,2 segundos por início de requisição fica abaixo do limite de 20 solicitações por minuto dos modelos gratuitos; o limite diário da conta continua aplicável.

## Consequências

- Na decisão original, o endpoint remoto de embeddings tinha preço listado zero e disponibilidade variável; o uso remoto é agora opt-in pela ADR 0018.
- Em modo live, texto de capítulos e consultas enviados para geração passa pelo OpenRouter e pelo provedor do modelo. Embeddings ficam locais por padrão.
- Busca semântica deixa de usar HNSW até que seja adotado um índice compatível, como subvetores com reranqueamento, ou uma redução vetorial avaliada.
- O espaçamento reduz 429 por excesso de chamadas por minuto, mas não aumenta a cota diária de modelos gratuitos nem evita 429 de capacidade do provedor.
- `.env.example` documenta `OPENROUTER_API_KEY` sem valor. O `.env` local ignorado pelo Git contém a chave fornecida pelo usuário e não deve ser exibido nem commitado.

## Validação

- Executado: `docker compose config --quiet` passou; `AI_ENGINE_MODE=live` e presença da chave local foram confirmados sem exibir seu valor.
- Executado: Compose recriado com sucesso. Builds do frontend, BFF, Core API e AI Engine passaram. Core API, BFF, frontend, Keycloak, Nginx, Ollama, Postgres, Redis, SeaweedFS, Mailpit e AI Engine ficaram saudáveis; worker e LiteLLM iniciaram.
- Executado: migration 036 aplicada ao banco existente; a coluna passou a `vector` sem dimensão fixa e a constraint confere `dimensions = vector_dims(embedding)`.
- Executado: LiteLLM iniciou e carregou `openrouter-context`, `openrouter-context-fallback` e `openrouter-embeddings`. Tentativa de atualização do mapa de custos falhou por indisponibilidade de DNS externo; LiteLLM usou o mapa local e iniciou normalmente.
- Não executado conforme política do repositório: testes/suíte funcional. Nenhuma chamada de inferência foi feita durante esta validação.
