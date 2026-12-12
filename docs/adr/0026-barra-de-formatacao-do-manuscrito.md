# ADR 0026: Barra de formatação do manuscrito

- **Status:** Aceito
- **Data:** 2026-12-09

## Contexto

A barra do editor precisa agrupar os comandos como uma faixa de edição, usar um conjunto uniforme de controles e tornar visíveis as ações comuns de formatação.

## Decisão

- Usar Font Awesome Free, versão fixada 7.3.1, nos ícones da interface do manuscrito; os seletores e botões de menu compartilham o mesmo estilo visual.
- Preservar a ordem visual da referência: área de transferência (com desfazer/refazer e pincel), fonte/caracteres, parágrafo, layout/quebras e revisão. Os comandos ficam em linhas alinhadas dentro de cada bloco.
- No bloco da área de transferência, destacar Colar com seta inferior para opções de formatação; posicionar Desfazer e Refazer lado a lado abaixo. As opções são manter a formatação original, combinar com o manuscrito e manter somente texto.
- No bloco Fonte, usar a primeira linha para fonte/tamanho, a segunda para cor, marca-texto, caixa e limpeza de formatação, e a terceira para negrito, itálico e sublinhado. Font Awesome Free não oferece um ícone dedicado “Tt”; representar a caixa com T maiúsculo e t menor.
- Manter estilo/parágrafo e alinhamento no bloco Parágrafo; mover recuo, entrelinha e espaço após parágrafo para Layout.
- Usar botões divididos para cor do texto e marca-texto: o ícone aplica a cor atual; a seta abre a paleta. A transformação de caixa também é dividida: o ícone alterna maiúsculas/minúsculas e a seta abre opções adicionais, incluindo iniciais maiúsculas.
- Manter o conteúdo do editor em comandos Tiptap: pincel de formatação, marca-texto e transformação de caixa preservam a seleção e o formato do documento.
- O pincel segue os atalhos do Word `Ctrl+Alt+C` e `Ctrl+Alt+V`; `Shift+F3` alterna entre caixa alta e baixa, e `Ctrl+Shift+A` aplica maiúsculas. `Esc` fecha menus abertos ou desativa o pincel.
- Os combos da faixa começam com uma opção desabilitada que descreve a função do controle. Menus e paletas fecham ao clicar fora; o menu de layout se posiciona conforme o espaço disponível.
- As marcações de quebra de página iniciam desativadas; o autor pode ativá-las na barra.
- Manter os avisos de atribuição e licença do Font Awesome no build do frontend.

## Consequências

- A barra e os controles de layout usam ícones Font Awesome; a sequência da referência permanece estável e os grupos usam linhas alinhadas.
- Cor do texto, marca-texto e caixa não apresentam um segundo seletor duplicado: cada ação usa um botão de aplicação e uma seta para opções.
- Revisão ortográfica aparece como uma única ação; manter os controles de marcas de parágrafo e quebras de página no bloco Layout, identificando as quebras com ícone de documento.
- O texto original e os marks Tiptap continuam estruturados como conteúdo do manuscrito.
- Atalhos e novos comandos requerem validação funcional manual/Playwright antes de o caso ser considerado concluído.
