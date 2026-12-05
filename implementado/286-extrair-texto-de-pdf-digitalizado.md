# UC-286 — Extrair texto de PDF digitalizado

**Prioridade:** P1
**Dependências:** UC-279
**Componentes:** Worker
**Estado:** especificado

## Objetivo e fluxo
Adicionar OCR local opcional por página sem texto, com idiomas configuráveis por/eng, limites de recursos e indicação de baixa qualidade; preservar original e página de origem; encaminhar blocos ao detector existente.

## Contratos e segurança
Reutilizar contratos OpenAPI e serviços existentes; documentar alterações antes de codificar. Core autoriza tenant, obra e artefato; jobs revalidam acesso antes de ler e aplicar resultados. Não registrar texto privado em logs. Em operações de UI, usar BFF e CoreUI; em operações locais de editor, não criar API desnecessária.

## Critérios de aceite
PDF escaneado fictício produz texto rastreável ou erro explícito; PDF misto não duplica texto; nenhum serviço externo.
Validar funcionalmente em bear-lore com dados fictícios, build e lint aplicáveis, sem testes unitários ou chamadas pagas. Registrar evidências, limitações e card.

## Fora do escopo
Sem garantia de fidelidade tipográfica ou correção automática.
