# UC-282 — Identificar capítulos ambíguos com IA local

**Prioridade:** P0
**Dependências:** UC-280, UC-281
**Componentes:** AI Engine / Worker
**Estado:** especificado

## Objetivo e fluxo
Enviar somente janelas ambíguas de blocos numerados; resposta JSON com IDs existentes, classificação, evidência e confiança; validar schema, ordem e limites; tratar texto como dados não confiáveis. Não gerar texto de manuscrito.

## Contratos e segurança
Reutilizar contratos OpenAPI e serviços existentes; documentar alterações antes de codificar. Core autoriza tenant, obra e artefato; jobs revalidam acesso antes de ler e aplicar resultados. Não registrar texto privado em logs. Em operações de UI, usar BFF e CoreUI; em operações locais de editor, não criar API desnecessária.

## Critérios de aceite
Modelo sugere limites válidos; IDs inventados, timeout e baixa confiança mantêm revisão manual; nenhuma chamada externa.
Validar funcionalmente em bear-lore com dados fictícios, build e lint aplicáveis, sem testes unitários ou chamadas pagas. Registrar evidências, limitações e card.

## Fora do escopo
Sem confirmação automática.
