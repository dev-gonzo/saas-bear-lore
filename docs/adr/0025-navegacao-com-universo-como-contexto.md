# ADR 0025: Navegação com Universo como contexto

- **Status:** Aceito
- **Data:** 2026-12-09

## Contexto

O Bear Lore é um aplicativo desktop local. O espaço de trabalho representa o contexto que reúne manuscritos e informações relacionadas, mas os termos de colaboração e propriedade, como `owner`, não fazem sentido na interface local.

## Decisão

- A interface chama o contexto ativo de **Universo**; a estrutura interna e os contratos existentes de workspace permanecem enquanto forem dependências do manuscrito.
- **Visão Geral** permanece fora de grupos e representa a visão geral da aplicação.
- O grupo **Universo** contém Visão geral do universo, Manuscritos, Conexões, Personagens, Locais, Chat e Fontes e Referências.
- O seletor permite criar e editar universos e não apresenta papel de proprietário.
- Manuscritos permanece na tela existente. Rotas de áreas ainda não funcionais são acessíveis e informam que estão em desenvolvimento; recursos não incluídos no escopo deixam de aparecer no menu.

## Consequências

- O rótulo de workspace segue nos contratos e no armazenamento até uma migração de dados/API separada.
- A navegação não sugere compartilhamento nem funcionalidades de catálogo, pesquisa ou curadoria que ainda não estejam prontas.
- A Visão Geral da aplicação e a visão geral do Universo têm rotas e propósitos distintos.
