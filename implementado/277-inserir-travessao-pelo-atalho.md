# UC-277 — Inserir travessão pelo atalho

**Prioridade:** P0
**Dependências:** UC-276
**Componentes:** Frontend
**Estado:** especificado

## Objetivo e fluxo
Registrar Ctrl+Alt+- no editor, incluindo Minus e NumpadSubtract quando reconhecidos; chamar o mesmo comando do botão, prevenir ação padrão apenas quando tratado, ignorar composição IME e AltGraph; documentar conflito de layout/SO.

## Contratos e segurança
Reutilizar contratos OpenAPI e serviços existentes; documentar alterações antes de codificar. Core autoriza tenant, obra e artefato; jobs revalidam acesso antes de ler e aplicar resultados. Não registrar texto privado em logs. Em operações de UI, usar BFF e CoreUI; em operações locais de editor, não criar API desnecessária.

## Critérios de aceite
Atalho funciona em editor editável com teclado ABNT2 quando entregue pelo navegador; fora do editor não intercepta; botão permanece alternativa.
Validar funcionalmente em bear-lore com dados fictícios, build e lint aplicáveis, sem testes unitários ou chamadas pagas. Registrar evidências, limitações e card.

## Fora do escopo
Sem atalhos globais ou outros caracteres.
