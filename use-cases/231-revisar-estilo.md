# UC-231 — Revisar estilo

**Épico:** EDITORIAL  
**Release:** MVP  
**Dependências diretas:** UC-229, UC-228  
**Componentes:** Frontend / BFF / Core API / AI Engine / LanguageTool  
**Estado:** implementação compilada; validação funcional pendente.

## Objetivo
Oferecer uma auditoria editorial consultiva do capítulo aberto, preservando a voz autoral e sem alterar o manuscrito. Identificar problemas concretos de estilo e padrões formulaicos que podem ocorrer em prosa gerada por IA, sem inferir ou alegar autoria.

## Fluxo e escopo
- A análise por IA só é executada após ação explícita do autor em **Revisão → Analisar estilo com IA**.
- A análise considera integralmente apenas o capítulo aberto. Não inicia em cada edição, não analisa a obra inteira e não persiste resultados como fatos canônicos.
- O LanguageTool continua responsável pela checagem local de ortografia, gramática e regras objetivas; suas ocorrências e os apontamentos editoriais de IA aparecem juntos na categoria Estilo, com a origem identificada.
- A IA apresenta diagnóstico geral e quantitativo, padrões recorrentes com frequência e parágrafos, pontos fortes/fracos e elementos a preservar. Cada apontamento deve ancorar trecho exato, explicar problema/efeito/estratégia e sugerir somente microtrecho opcional.
- Aplicar uma sugestão continua sendo decisão do autor. A revisão nunca reescreve capítulo ou parágrafo completo.

## Padrões editoriais
Aplicar hierarquia entre problemas técnicos, clareza, estilo, padrões formulaicos e oportunidades. Considerar paralelismo negativo, concentração de “como se”, abstrações, conectores, reações corporais intercambiáveis, metáforas genéricas, fragmentação mecânica, isolamento dramático, tríades, microcliffhangers, escada de revelações, beats repetidos, simetria e intercambialidade. Avaliar recorrência e contexto, não palavras isoladas. Preservar recursos legítimos do gênero, ambiguidades, silêncio, voz, repetição funcional e estranheza. Não inventar fatos ou lore nem sugerir mudanças cosméticas.

## Contrato
- `POST /api/works/{id}/review/style-check`, entrada `text` (1–60.000 caracteres) e `language`.
- Core valida a associação e permissão da obra antes de chamar o AI Engine.
- O processo de IA usa a configuração **Revisão assistida** (modelo local por padrão; provedor externo somente se configurado pelo autor). A chamada externa só ocorre após o clique explícito.
- Retorno inclui relatório do capítulo e ocorrências ancoradas em offsets UTF-16; o original permanece intacto.

## Validação pendente
- A compilação Angular, AI Engine e Core API/BFF passou nesta entrega.
- Validação funcional da análise e da aplicação de sugestão permanece pendente, pois a política atual proíbe executar ou criar testes.
- Não foram feitas chamadas a provedores pagos nem análise de manuscrito real.
