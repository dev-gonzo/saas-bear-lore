# ADR-0028 — Auditoria editorial de estilo por capítulo

- Status: Aceita
- Data: 2026-12-09

## Contexto

A aba Estilo recebia apenas ocorrências genéricas do LanguageTool. A configuração do processo “Revisão assistida” não era chamada por esse fluxo, e o LanguageTool sozinho não faz leitura editorial contextual de um capítulo.

## Decisão

- Combinar a checagem local do LanguageTool com uma análise consultiva de IA, mantendo a origem de cada ocorrência visível.
- Executar a análise de IA somente após ação explícita do autor e limitada ao capítulo atualmente aberto; não analisar automaticamente a cada edição nem a obra inteira.
- Usar o modelo configurado no processo Revisão assistida. A instalação padrão usa IA local; provedor externo só é chamado por decisão explícita do autor e se estiver configurado.
- Exigir diagnóstico, localização em parágrafo, motivo, estratégia e proposta pontual. A IA preserva a voz e não reescreve o manuscrito.
- Tratar padrões formulaicos como sinais para revisão editorial, nunca como prova de autoria por IA. Manter o texto original intacto e deixar toda aplicação sob controle do autor.
- Não persistir as observações do capítulo como fatos canônicos; elas são resultado sob demanda.

## Consequências

- A revisão de estilo pode levar mais tempo e mostra o estado “Analisando estilo…” durante a solicitação.
- O painel pode combinar correções objetivas do LanguageTool e análise contextual da IA sem tornar a IA parte do autosave ou do revisor automático.
- A análise funcional permanece pendente de validação conforme a política vigente que proíbe testes.
