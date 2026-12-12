# ADR-0023 — Conteúdo autoral em Referências e Notas

- Status: Aceita
- Data: 2026-12-09

## Contexto

O escritor precisa registrar informações próprias sobre a obra, separadas do texto do manuscrito, e relacioná-las às entidades já identificadas. As notas precisam acompanhar o capítulo a que pertencem e aparecer na ordem da estrutura do manuscrito.

## Decisão

- Referências são registros autorais por obra, tipados e formatados, com vínculo opcional a uma entidade da mesma obra/workspace.
- Notas são registros autorais por capítulo, com título opcional e conteúdo formatado. A listagem é ordenada pela posição da parte/capítulo e, dentro do capítulo, pela criação.
- Vínculos podem ser escolhidos manualmente entre os itens do Conteúdo ou sugeridos por LLM somente após ação explícita do escritor; a sugestão valida um ID da lista permitida antes de gravar.
- O BFF encaminha as operações; Core API valida workspace, obra, capítulo, capacidade de escrita e escopo da entidade vinculada.
- A conversa renderiza tabelas Markdown e rola ao topo da resposta recém-gerada. Referências de fonte levam ao capítulo e tentam destacar o trecho recebido.

## Consequências

- Conteúdo HTML e texto derivado são persistidos em tabelas próprias, sem alterar o texto canônico do manuscrito.
- A sugestão de vínculo pode incorrer em custo de IA apenas quando o escritor a aciona.
- A UI sanitiza HTML ao renderizar por meio do binding seguro do Angular.
