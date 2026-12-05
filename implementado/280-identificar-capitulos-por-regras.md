# UC-280 — Identificar capítulos por regras

**Prioridade:** P0
**Dependências:** UC-278, UC-279
**Componentes:** AI Engine / Worker
**Estado:** especificado

## Objetivo e fluxo
Usar estilos, títulos, numeração, padrões Capítulo/Chapter, prólogo e epílogo; distinguir sumário e cabeçalhos repetidos; gerar candidatos com block_id, título, posição, evidência e estado resolved/ambiguous. Manter texto integral e ordem.

## Contratos e segurança
Reutilizar contratos OpenAPI e serviços existentes; documentar alterações antes de codificar. Core autoriza tenant, obra e artefato; jobs revalidam acesso antes de ler e aplicar resultados. Não registrar texto privado em logs. Em operações de UI, usar BFF e CoreUI; em operações locais de editor, não criar API desnecessária.

## Critérios de aceite
Documento com capítulos claros não chama IA; títulos ambíguos e texto sem títulos são sinalizados; nenhum bloco é perdido.
Validar funcionalmente em bear-lore com dados fictícios, build e lint aplicáveis, sem testes unitários ou chamadas pagas. Registrar evidências, limitações e card.

## Fora do escopo
Sem IA ou persistência de manuscrito.
