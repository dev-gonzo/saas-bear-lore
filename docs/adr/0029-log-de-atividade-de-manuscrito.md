# ADR-0029 — Log de atividade de manuscrito

- Status: Aceita
- Data: 2026-12-11

## Contexto

As estatísticas de palavras não devem ser reconstruídas do texto atual nem do histórico de revisões. O texto importado e o conteúdo existente antes do início do log não representam escrita registrada pelo aplicativo. Exportações também precisam manter um registro útil caso o manuscrito seja removido.

## Decisão

- Registrar um evento imutável `SAVE` na mesma transação que cria uma revisão de conteúdo alterado.
- Guardar contagem de palavras no salvamento, delta, palavras adicionadas e removidas, caracteres, manuscrito, seção, horário e autor; não guardar o conteúdo textual no log.
- Tratar texto importado e texto pré-existente como baseline: a métrica começa a acumular com as mudanças registradas no log.
- Calcular palavras escritas no dashboard a partir dos deltas dos eventos `SAVE`, sem incluir dados importados ou fazer backfill histórico.
- Registrar `EXPORT` depois da geração bem-sucedida, com título do manuscrito como cópia, formato, extensão, data, escopo, contagens, tamanho do arquivo e autor.
- Não criar chaves estrangeiras do log para obras ou manuscritos, preservando os dados descritivos da exportação após a exclusão do original.

## Consequências

- A estatística inicia a partir dos salvamentos registrados após esta mudança; ela não infere escrita antiga.
- O saldo líquido reflete palavras acrescentadas menos removidas. Os eventos preservam os dois valores para estatísticas futuras.
- O log mantém metadados de exportação sem armazenar o manuscrito exportado.
