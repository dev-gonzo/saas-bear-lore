# UC-278 — Extrair estrutura de DOCX

**Prioridade:** P0
**Dependências:** UC-100, UC-069
**Componentes:** Core / Worker
**Estado:** especificado

## Objetivo e fluxo
Extrair blocos ordenados com IDs estáveis, texto, estilos, níveis de título, negrito, itálico e origem; reutilizar conversor existente, sem gravar capítulos. Validar ZIP e limites; não executar macros nem buscar links externos.

## Contratos e segurança
Reutilizar contratos OpenAPI e serviços existentes; documentar alterações antes de codificar. Core autoriza tenant, obra e artefato; jobs revalidam acesso antes de ler e aplicar resultados. Não registrar texto privado em logs. Em operações de UI, usar BFF e CoreUI; em operações locais de editor, não criar API desnecessária.

## Critérios de aceite
DOCX fictício com títulos e diálogos preserva ordem e texto; arquivo inválido falha sem perda do original.
Validar funcionalmente em bear-lore com dados fictícios, build e lint aplicáveis, sem testes unitários ou chamadas pagas. Registrar evidências, limitações e card.

## Fora do escopo
Sem .doc legado, identificação de capítulos ou OCR.
