# ADR 0022 — Semântica de reprocessamento forçado

## Estado

Aceita.

## Contexto

Uma solicitação forçada podia reutilizar um job comum já ativo, herdando sua política de pular capítulos atuais. Capítulos sem texto também eram contados como pulados, sem distinção entre atualização incremental e reprocessamento explícito.

## Decisão

- `force=true` não reutiliza job ativo `force=false`: cancela o job comum e cria um novo job forçado.
- Uma solicitação não reutiliza job ativo com política diferente: `Atualizar` cancela um job de reprocessamento ativo e inicia um incremental; `Reprocessar` cancela um job incremental e inicia um forçado.
- Em job forçado, nenhum capítulo com conteúdo pode ser considerado pronto por hash; todos são enviados novamente à análise, com nova geração de chunks e embeddings.
- Um capítulo vazio em reprocessamento forçado causa falha explícita, em vez de ser silenciosamente contado como pulado.
- Solicitações incrementais (`force=false`) continuam pulando capítulos cujo conteúdo não mudou.
- Iniciar um reprocessamento não apaga os índices derivados da obra inteira. Cada capítulo mantém o contexto anterior até o resultado novo ser salvo, e a gravação do capítulo substitui seus derivados de forma transacional.

## Consequências

- “Reprocessar tudo” garante nova análise dos capítulos com conteúdo e a posterior consolidação.
- “Atualizar” processa somente capítulos ausentes ou cujo hash não corresponde ao manuscrito atual, inclusive quando substitui um reprocessamento cancelado.
- O reprocessamento forçado gera novas chamadas de modelo e embeddings para todos os capítulos com conteúdo.
- Se existir job comum em andamento, ele é cancelado antes de iniciar o forçado; a chamada já em trânsito pode terminar, mas o callback do job cancelado não deve persistir resultado.
- Os dados derivados permanecem disponíveis enquanto o job reconstrói os capítulos e são substituídos capítulo a capítulo.

## Validação

- Logs locais em `%APPDATA%/bear-lore-desktop/logs` mostraram o job `28881aa8-8b66-4d22-b188-edd0c79c6aab` avançando em callbacks por capítulo; o terceiro resultado chegou após uma chamada de contextualização local de aproximadamente 2 minutos. O payload do job não é registrado, portanto os logs não permitem afirmar qual botão iniciou essa execução.
- Executado nesta alteração: `gofmt -w internal/http/contextualization.go` e `go build ./...` em `core-api/` — compilação concluída sem erros; `npm run build` em `frontend/` — compilação concluída, com avisos Sass de depreciação e orçamento de bundle acima do limite configurado.
- Não executados nesta alteração: testes ou novas inferências.

- Executado: `go build ./...`; análise sintática AST dos módulos Python; `docker compose config --quiet`; imagens Core API/worker reconstruídas; Core API healthy e worker respondeu `pong` após recriação.
- Executado: confirmado que não havia jobs ativos antes da implantação; nenhum reprocessamento foi iniciado automaticamente.
- Não executados: testes nem inferências de IA.
