# UC-274 — Provisionar Ollama local

**Prioridade:** P0
**Dependências:** UC-003
**Componentes:** Infraestrutura
**Estado:** especificado

## Objetivo e fluxo
Adicionar serviço Ollama em perfil ai-local do Compose bear-lore, volume de modelos e healthcheck; GPU NVIDIA opcional via configuração local, CPU como alternativa. Não expor porta publicamente; fixar versão e documentar pull explícito do modelo.

## Contratos e segurança
Reutilizar contratos OpenAPI e serviços existentes; documentar alterações antes de codificar. Core autoriza tenant, obra e artefato; jobs revalidam acesso antes de ler e aplicar resultados. Não registrar texto privado em logs. Em operações de UI, usar BFF e CoreUI; em operações locais de editor, não criar API desnecessária.

## Critérios de aceite
O serviço inicia isoladamente, mantém modelo após restart e não exige credencial externa.
Validar funcionalmente em bear-lore com dados fictícios, build e lint aplicáveis, sem testes unitários ou chamadas pagas. Registrar evidências, limitações e card.

## Fora do escopo
Sem integração LiteLLM.
