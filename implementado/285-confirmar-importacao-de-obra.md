# UC-285 — Confirmar importação de obra

**Prioridade:** P0
**Dependências:** UC-284, UC-086, UC-052, UC-077, UC-078, UC-069
**Componentes:** Core / BFF / Frontend
**Estado:** especificado

## Objetivo e fluxo
Confirmar plano revisado e título da nova obra; criar obra, manuscrito, parte padrão quando necessária, capítulos ordenados e uma cena inicial por capítulo, com Tiptap JSON sanitizado e revisão inicial; vincular original e evidências. Transação atômica e chave de idempotência por tenant; não sobrescrever obra existente.

## Contratos e segurança
Reutilizar contratos OpenAPI e serviços existentes; documentar alterações antes de codificar. Core autoriza tenant, obra e artefato; jobs revalidam acesso antes de ler e aplicar resultados. Não registrar texto privado em logs. Em operações de UI, usar BFF e CoreUI; em operações locais de editor, não criar API desnecessária.

## Critérios de aceite
Importação de três capítulos cria três capítulos na ordem, com conteúdo integral; retry não duplica; falha reverte criação; outro tenant não acessa.
Validar funcionalmente em bear-lore com dados fictícios, build e lint aplicáveis, sem testes unitários ou chamadas pagas. Registrar evidências, limitações e card.

## Fora do escopo
Sem extração narrativa, publicação ou importação sobre obra existente.
