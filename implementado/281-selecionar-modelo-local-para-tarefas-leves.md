# UC-281 — Selecionar modelo local para tarefas leves

**Prioridade:** P0
**Dependências:** UC-275, UC-174, UC-176
**Componentes:** AI Engine
**Estado:** especificado

## Objetivo e fluxo
Reutilizar registro de skills e provedores; configurar política local-only para classificação estrutural, com limite de contexto, timeout, concorrência, auditoria e mock padrão. Revalidar autorização do tenant; sem envio externo.

## Contratos e segurança
Reutilizar contratos OpenAPI e serviços existentes; documentar alterações antes de codificar. Core autoriza tenant, obra e artefato; jobs revalidam acesso antes de ler e aplicar resultados. Não registrar texto privado em logs. Em operações de UI, usar BFF e CoreUI; em operações locais de editor, não criar API desnecessária.

## Critérios de aceite
Fixture mock não chama modelo; modo local autorizado usa alias local-small; falha não aciona provedor pago.
Validar funcionalmente em bear-lore com dados fictícios, build e lint aplicáveis, sem testes unitários ou chamadas pagas. Registrar evidências, limitações e card.

## Fora do escopo
Sem nova skill de identificação.
