# UC-275 — Registrar modelo local no LiteLLM

**Prioridade:** P0
**Dependências:** UC-274, UC-021
**Componentes:** Infraestrutura / AI Engine
**Estado:** especificado

## Objetivo e fluxo
Configurar alias local-small para modelo configurável (candidato qwen3:4b quantizado), endpoint interno ollama:11434 e timeout; chave interna do gateway; sem fallback externo. Validar licença e disponibilidade do tag.

## Contratos e segurança
Reutilizar contratos OpenAPI e serviços existentes; documentar alterações antes de codificar. Core autoriza tenant, obra e artefato; jobs revalidam acesso antes de ler e aplicar resultados. Não registrar texto privado em logs. Em operações de UI, usar BFF e CoreUI; em operações locais de editor, não criar API desnecessária.

## Critérios de aceite
Uma chamada fictícia em português via gateway retorna resposta; indisponibilidade gera erro tratável sem chamada externa.
Validar funcionalmente em bear-lore com dados fictícios, build e lint aplicáveis, sem testes unitários ou chamadas pagas. Registrar evidências, limitações e card.

## Fora do escopo
Sem roteamento de skills.
