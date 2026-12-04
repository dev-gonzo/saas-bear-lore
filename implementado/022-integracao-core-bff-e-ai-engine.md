# UC-022 — Integração Core, BFF e AI Engine

**Dependências:** UC-017, UC-018, UC-019, UC-021

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Definir autorização de operações IA, contexto tenant/artefato, contratos REST/SSE e cancelamento; configurar clientes nos dois sentidos somente após serviços independentes existirem. Usar operação técnica mock.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Fluxo autenticado retorna mock; contexto cruzado rejeitado; SSE encerra corretamente.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
