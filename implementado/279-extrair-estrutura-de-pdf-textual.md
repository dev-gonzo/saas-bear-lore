# UC-279 — Extrair estrutura de PDF textual

**Prioridade:** P0
**Dependências:** UC-062, UC-069, UC-023
**Componentes:** Worker
**Estado:** especificado

## Objetivo e fluxo
Extrair blocos ordenados por página, coordenadas quando disponíveis e texto; detectar páginas sem camada textual e sinalizar ordem ambígua, cabeçalhos e rodapés sem descartar silenciosamente.

## Contratos e segurança
Reutilizar contratos OpenAPI e serviços existentes; documentar alterações antes de codificar. Core autoriza tenant, obra e artefato; jobs revalidam acesso antes de ler e aplicar resultados. Não registrar texto privado em logs. Em operações de UI, usar BFF e CoreUI; em operações locais de editor, não criar API desnecessária.

## Critérios de aceite
PDF textual gera blocos com página de origem; PDF protegido ou escaneado recebe estado explícito, sem sucesso falso.
Validar funcionalmente em bear-lore com dados fictícios, build e lint aplicáveis, sem testes unitários ou chamadas pagas. Registrar evidências, limitações e card.

## Fora do escopo
Sem OCR ou criação de capítulos.
