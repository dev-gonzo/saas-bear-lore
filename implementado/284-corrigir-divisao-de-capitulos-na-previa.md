# UC-284 — Corrigir divisão de capítulos na prévia

**Prioridade:** P0
**Dependências:** UC-283
**Componentes:** Frontend / BFF / Core
**Estado:** especificado

## Objetivo e fluxo
Permitir ajustar limites entre blocos, unir/dividir e renomear capítulos propostos; guardar revisão do plano; manter cobertura integral sem sobreposição e opção de capítulo único.

## Contratos e segurança
Reutilizar contratos OpenAPI e serviços existentes; documentar alterações antes de codificar. Core autoriza tenant, obra e artefato; jobs revalidam acesso antes de ler e aplicar resultados. Não registrar texto privado em logs. Em operações de UI, usar BFF e CoreUI; em operações locais de editor, não criar API desnecessária.

## Critérios de aceite
Correção preserva texto e ordem; plano inválido ou versão concorrente é rejeitado.
Validar funcionalmente em bear-lore com dados fictícios, build e lint aplicáveis, sem testes unitários ou chamadas pagas. Registrar evidências, limitações e card.

## Fora do escopo
Sem edição do texto original ou commit.
