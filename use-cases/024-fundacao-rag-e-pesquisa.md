# UC-024 — Fundação RAG e pesquisa

**Dependências:** UC-018, UC-019, UC-021, UC-023

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Definir contratos de chunks, embeddings, modelo/dimensão, escopo, evidência e busca híbrida; configurar pgvector/FTS com fixture técnica isolada; reservar adaptador de pesquisa externa desabilitado.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Consulta técnica com filtro tenant não retorna dados alheios; nenhum índice de manuscrito real ou pesquisa paga.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
