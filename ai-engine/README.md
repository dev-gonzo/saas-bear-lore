# AI Engine e Worker

O AI Engine inicia em `AI_ENGINE_MODE=mock`; no Compose local, geração textual e embeddings usam modelos servidos pelo Ollama local, sem chamadas a provedores pagos. Embeddings de manuscritos usam `nomic-embed-text:v1.5`; o modelo é baixado pelo Compose e persistido no volume `ollama-models`.

O Worker Celery usa Redis autenticado. Em cada capítulo, envia o texto integral ao LLM com o schema de estrutura, entidades, eventos e relações; após processar os capítulos, executa uma chamada separada para consolidar resultados e evidências da obra. Embeddings continuam sendo gerados pelo `nomic-embed-text:v1.5` local em lotes e nos mesmos chunks já definidos, inclusive em modo live. A consolidação fica registrada como etapa final do job; uma falha nela marca o job como `FAILED`, preservando capítulos e vetores já gravados.

No Compose local, o Ollama solicita a GPU NVIDIA do host. No Windows, o Docker Desktop precisa usar backend WSL 2 com GPU-PV habilitado; confirme `library=cuda` nos logs do Ollama. Sem GPU, o serviço pode executar na CPU e responder muito mais devagar.
