# UC-276 — Inserir travessão pelo botão

**Prioridade:** P0
**Dependências:** UC-084
**Componentes:** Frontend
**Estado:** especificado

## Objetivo e fluxo
Adicionar comando Tiptap único para inserir U+2014 no cursor ou substituir seleção, restaurando foco; botão acessível na toolbar CoreUI, desabilitado em leitura. Preservar undo/redo e formatação.

## Contratos e segurança
Reutilizar contratos OpenAPI e serviços existentes; documentar alterações antes de codificar. Core autoriza tenant, obra e artefato; jobs revalidam acesso antes de ler e aplicar resultados. Não registrar texto privado em logs. Em operações de UI, usar BFF e CoreUI; em operações locais de editor, não criar API desnecessária.

## Critérios de aceite
Clique insere — exatamente uma vez; desfazer restaura texto; seleção e foco funcionam.
Validar funcionalmente em bear-lore com dados fictícios, build e lint aplicáveis, sem testes unitários ou chamadas pagas. Registrar evidências, limitações e card.

## Fora do escopo
Sem atalho ou substituição automática de hífens.
