# ADR 0012 — Embeddings locais na contextualização de manuscritos

**Status:** Aceita  
**Data:** 2026-12-07

## Contexto

A contextualização já segmenta e persiste trechos, mas o chat recupera contexto principalmente por FTS e correspondência lexical. A tabela genérica de embeddings usa vetores de mock e não atende busca semântica de manuscritos.

## Decisão

- Usar o modelo local `nomic-embed-text:v1.5` via API `/api/embed` do Ollama, sem chamadas pagas.
- Usar `qwen3:4b-instruct-2507-q4_K_M` local para validar entidades e interpretar eventos. A variante Instruct evita o raciocínio estendido durante a extração estruturada. O serviço Ollama reserva a GPU NVIDIA no Compose para descarregar todas as camadas compatíveis e acelerar a inferência.
- Gerar embeddings dos trechos no job Celery assíncrono existente, em lote por capítulo; prefixar documentos e consultas conforme o modelo.
- Persistir vetores de 768 dimensões em `platform.chapter_chunk_embeddings`, versionados pelo modelo e hash do conteúdo, com pgvector e índice HNSW.
- Na conversa, combinar candidatos da busca semântica com FTS, vizinhança e expansão por entidades; limitar a recuperação ao workspace e à obra autorizados.
- Em reprocessamento forçado de dados de teste, permitir limpar índices derivados. O texto do manuscrito permanece a fonte canônica e nunca é removido por essa limpeza.

## Consequências

- A primeira inicialização do Ollama baixa o modelo fixado; AI Engine e worker aguardam a saúde do serviço.
- No Docker Desktop para Windows, o Ollama requer backend WSL 2 com GPU-PV NVIDIA habilitado; se o container não detectar CUDA, a inferência local cai para CPU e fica muito mais lenta.
- Falha ou dimensão incompatível do modelo impede salvar o capítulo processado; o índice anterior daquele capítulo permanece pela transação atômica.
- Índices existentes de manuscritos precisam ser reconstruídos pelo job de contextualização para obter embeddings.
- Qualidade semântica depende de medir a recuperação em consultas representativas; FTS continua como sinal complementar e fallback.
