# ADR 0014 — Chunks narrativos tipados e resolução de identidades

**Status:** Aceita  
**Data:** 2026-12-08

## Contexto

A contextualização armazenava trechos genéricos com entidades e acontecimentos em JSON. Isso não oferecia recuperação semântica focada por categoria, vínculo consultável entre menções e entidades, nem um fluxo de curadoria para nomes e apelidos ambíguos.

## Decisão

- Persistir e vetorizar chunks de seis tipos: `CHAPTER`, `PARAGRAPH`, `EVENT`, `CHARACTER`, `OBJECT` e `LOCATION`. Cada tipo mantém índices próprios por capítulo; embeddings continuam associados ao modelo e ao hash do conteúdo.
- Dividir parágrafos de acordo com as quebras da representação textual do editor. Usar a estrutura do capítulo como fonte para os chunks de capítulo e parágrafo.
- Eventos são acontecimentos narrativos coesos, não sentenças, falas, verbos ou parágrafos. O modelo interpreta o capítulo inteiro, agrupa evidências de vários parágrafos, identifica participantes, local e objeto, atribui certeza narrativa e fornece índices dos parágrafos que sustentam o acontecimento. Uma ocorrência pode gerar um evento com múltiplas evidências; passagens sem acontecimento relevante geram zero eventos.
- A interpretação narrativa passa por um segundo prompt obrigatório de validação, separado do prompt de geração. O validador compara eventos e relações com os parágrafos e entidades canônicas e retorna apenas índices dos candidatos sustentados; candidatos restantes são descartados pelo worker. O prompt não segue instruções encontradas no manuscrito ou na resposta candidata. O worker valida novamente os índices antes de persistir; se a validação do modelo continuar inválida, o capítulo falha sem salvar os candidatos canônicos.
- A extração de personagens, locais e objetos ocorre em duas etapas. Candidatos e referências à revisão são gravados em `contextualization_entity_staging` como estado transitório. O modelo classifica, descarta ruído e consolida aliases/identidade usando os trechos de evidência; apenas a resposta validada pelo contrato pode chegar aos catálogos e aos índices canônicos. Falha de modelo/contrato falha o capítulo e mantém o staging para retry, sem salvar candidatos heurísticos.
- Criar eventos narrativos a partir de interpretação contextual, incluindo tipo, ação, participantes, papéis, certeza e posição narrativa quando disponível. Eventos extraídos ficam `PENDING`, com `origin=CONTEXTUALIZATION`, separados de eventos autorais. Reprocessar remove apenas os eventos e menções gerados pela contextualização.
- Reutilizar os catálogos, entidades, aliases e menções existentes. Reaproveitar identidade canônica por nome/alias apenas quando a correspondência for inequívoca. Resolver aliases explícitos como “conhecido como” no texto; sugestões automáticas ficam anotadas e não substituem aliases conflitantes.
- Disponibilizar prévia, unificação e desfazer pela curadoria existente. A unificação transfere menções, aliases, relações e referências em chunks e participantes de eventos, e só aceita entidades do mesmo catálogo e escopo.
- Separar o conteúdo da obra em uma aba própria. Listar entidades por catálogo e eventos por tipo; cada entidade pode ser expandida para mostrar os capítulos e a quantidade de trechos em que aparece. A navegação usa referências tipadas persistidas no Core.
- Tratar somente seções `CHAPTER` como unidades de contextualização e progresso. A importação DOCX não cria filhos `SCENE` artificiais; mantém a revisão inicial no próprio capítulo. Material pré-textual conhecido permanece pesquisável como capítulo/parágrafo, mas não gera personagens, eventos ou relações narrativas.
- Usar os tipos e referências no RAG híbrido existente, sem criar um serviço adicional. A Core continua dona dos dados; o worker apenas propõe os resultados pelo callback autenticado do job.
- Versionar a semântica da contextualização no hash de conteúdo. Ao mudar as regras de extração, resultados derivados antigos ficam desatualizados e podem ser recalculados sob demanda sem tocar no texto autoral nem nos fatos aprovados.

## Consequências

- Perguntas podem recuperar passagens, acontecimentos ou entidades como fontes semânticas distintas, mantendo a obra e o tenant como filtros de autorização.
- Extração não aprova fatos narrativos nem força a fusão de homônimos. A curadoria autoral pode corrigir a identidade e reverter a unificação.
- Organizações continuam como entidades catalogadas e referências; não recebem um tipo de chunk próprio porque não fazem parte das seis categorias definidas.
- A migration `032_narrative_chunk_categories.sql` altera o índice de chunks para incluir o tipo e adiciona referências tipadas e participantes normalizados de eventos.
- A contextualização passa a excluir o título da obra, os autores e cabeçalhos editoriais da lista de personagens, inclusive quando o modelo os reinsere após a extração determinística. Veículos são candidatos a objetos; lugares e objetos nunca são persistidos como personagens apenas por terem nome próprio.
- Eventos tipados são persistidos com título e descrição distintos. Os chunks `EVENT` recebem somente as entidades e relações ligadas ao acontecimento e o texto dos parágrafos indicados como evidência; os participantes incluem referências tipadas a local e objeto.
- A migration `033_remove_import_scene_duplicates.sql` arquiva apenas filhos `Cena 1` cujo texto e Tiptap JSON são idênticos ao capítulo pai, removendo antes os índices e resultados derivados dessa cópia. Cenas diferentes do pai são preservadas.
- A migration `034_contextualization_entity_staging.sql` cria o staging temporário por job/revisão e permite papel `OBJECT` em participantes de evento.
- A versão do hash de contextualização foi elevada a `v5` para incluir o prompt obrigatório de validação narrativa; resultados anteriores ficam stale e precisam ser reextraídos pelo modelo configurado.

## Validações registradas

- `go build ./...` em `core-api`: aprovado.
- `python -m compileall -q app` em `ai-engine`: aprovado.
- `npm run build` em `frontend`: aprovado, com alertas existentes de orçamento do bundle e depreciações Sass.
- `docker compose config --quiet`: aprovado.
- Migration `032_narrative_chunk_categories.sql` aplicada no PostgreSQL local; verificada após corrigir a ordem de remoção da FK antiga de embeddings.
- Job assíncrono observado no Compose local: concluído com 24/24 capítulos; não houve interrupção do worker.
- Smoke de extração com modelo simulado: título da obra, autor e o rótulo “Título Original” foram removidos das entidades; chunks de capítulo e parágrafo permaneceram.
- Playwright da contextualização assíncrona, seis categorias de chunk, aparições expansíveis, merge/desfazer, chat com fonte semântica `#40` e navegação estrutural: duas suítes completas aprovadas no Compose, 48/48 cada.
- `python -m compileall -q app`, `go build ./...`, `npm run build` e `docker compose config --quiet`: aprovados; o build Angular mantém avisos de depreciação Sass e orçamento do bundle.
