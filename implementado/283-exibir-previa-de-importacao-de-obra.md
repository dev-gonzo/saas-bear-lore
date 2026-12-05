# UC-283 — Exibir prévia de importação de obra

**Prioridade:** P0
**Dependências:** UC-280, UC-079, UC-068
**Componentes:** Frontend / BFF / Core
**Estado:** especificado

## Objetivo e fluxo
Expor rascunho de importação privado com artefato/version, blocos, candidatos e avisos; permitir selecionar arquivo Word DOCX ou PDF textual pela biblioteca existente; mostrar título, capítulos, conteúdo e trechos não classificados. Integrar sugestões do UC-282 quando disponível.

## Contratos e segurança
Reutilizar contratos OpenAPI e serviços existentes; documentar alterações antes de codificar. Core autoriza tenant, obra e artefato; jobs revalidam acesso antes de ler e aplicar resultados. Não registrar texto privado em logs. Em operações de UI, usar BFF e CoreUI; em operações locais de editor, não criar API desnecessária.

## Critérios de aceite
Prévia mostra todos os blocos e ordem sem criar obra; acesso de outro tenant negado.
Validar funcionalmente em bear-lore com dados fictícios, build e lint aplicáveis, sem testes unitários ou chamadas pagas. Registrar evidências, limitações e card.

## Fora do escopo
Sem edição de limites ou commit.
