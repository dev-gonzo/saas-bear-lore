# UC-018 — Fundação multi-tenant

**Dependências:** UC-004, UC-016, UC-017

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Definir contexto autorizado, papéis runtime/migration, padrão RLS transacional e chaves compostas; fixture técnica de dois tenants sem modelagem literária. Definir política de cache e logs.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Smoke check demonstra que tenant A não lê/escreve dados de B; pool não vaza contexto; ausência de tenant falha fechada.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
