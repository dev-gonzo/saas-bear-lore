# ADR 0020 — Meta Muse Ember como único modelo remoto

## Estado

Aceita.

## Contexto

O deployment Gemma vinha falhando durante contextualização e consolidação, gerando tentativas extras pelo fallback. A consolidação também pode rejeitar uma saída que não corresponda ao schema esperado.

## Decisão

- Usar `openrouter/meta/muse-ember-1.1:free` como único modelo remoto de chat e contextualização.
- Remover o deployment Gemma e o fallback LiteLLM para outro modelo.
- Manter a seleção de provedor interno à OpenRouter para o slug Meta escolhido; não configurar um segundo modelo como fallback.
- Manter embeddings locais no Ollama por padrão, conforme ADR 0018.

## Consequências

- Cada inferência remota usa o modelo Meta selecionado; o LiteLLM não tenta Gemma em caso de erro.
- Erros do modelo Meta serão reportados diretamente e não gerarão uma segunda chamada de fallback.
- Esta decisão altera a configuração local do Compose e o `.env.example`; uma recriação do serviço LiteLLM é necessária para aplicar a configuração em execução.

## Validação

- Executado: `docker compose config --quiet`; LiteLLM recriado e em execução com `openrouter/meta/muse-ember-1.1:free` como deployment único de chat.
- Não executar testes nem chamadas de inferência durante esta alteração.
