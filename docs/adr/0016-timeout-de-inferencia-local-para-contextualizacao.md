# ADR 0016 — Timeout de inferência local para contextualização

## Estado

Aceita.

## Contexto

Nos logs do job `4b111bad-edcd-4484-8706-f5a341238030`, a validação de entidades do Prólogo foi concluída, mas a interpretação narrativa do capítulo inteiro excedeu 120 segundos. O LiteLLM encerrou a chamada; a Core marcou o job como `FAILED` sem persistir resultado parcial. Os logs do Ollama indicaram janela de contexto de 4096 tokens e descarregamento parcial em CPU.

## Decisão

- Aumentar para 600 segundos o limite da chamada de contextualização no AI Engine e no deployment `local-context` do LiteLLM. A chamada continua limitada e o estado durável do job continua sendo atualizado em caso de falha.
- Expor `LITELLM_CONTEXT_TIMEOUT_SECONDS` na configuração do Compose, com padrão local de 600 segundos.
- Aumentar a janela padrão do Ollama local para 8192 tokens via `OLLAMA_CONTEXT_LENGTH`, permitindo enviar capítulos longos sem depender do padrão de 4096 tokens.
- Fazer o bootstrap do Ollama baixar o identificador de modelo usado pelo LiteLLM: `qwen3:4b-instruct-2507-q4_K_M`.

## Consequências

- Capítulos longos podem levar vários minutos no hardware local, especialmente quando parte do modelo executa em CPU.
- A janela maior consome mais memória durante a inferência; hardware local insuficiente pode reduzir o descarregamento para GPU e aumentar a latência.
- O timeout não resolve prompts maiores que 8192 tokens ou falta de memória; esses casos devem ser identificados separadamente nos logs do Ollama/LiteLLM.
- O volume persistente continua armazenando os modelos; o bootstrap verifica o nome exato antes de baixar.

## Validação

- Pendente: `docker compose config --quiet`, reinício dos serviços do projeto `bear-lore`, health checks e execução de contextualização sintética para confirmar a conclusão de capítulo longo.
