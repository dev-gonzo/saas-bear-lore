# UC-002 — Contratos e convenções

**Dependências:** UC-001

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Criar estrutura OpenAPI e JSON Schema, convenções de erros, IDs, autenticação, tenant, SSE, jobs e health. Definir versionamento e geração de clientes sem endpoints de negócio.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Contratos mínimos de health e envelopes validados; nenhuma dependência de serviços em execução.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
