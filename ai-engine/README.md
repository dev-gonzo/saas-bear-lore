# AI Engine e Worker

O AI Engine inicia em `AI_ENGINE_MODE=mock`; não chama LiteLLM nem provedores externos. Os dois health checks apenas confirmam o processo e a configuração mock.

O Worker Celery usa Redis autenticado e a fila `bear-lore.technical`. A tarefa `technical_echo` é técnica, idempotente e sem efeitos de domínio; tem timeout e até duas retentativas para falhas transitórias.
