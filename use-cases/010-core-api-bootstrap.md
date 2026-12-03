# UC-010 — Core API — bootstrap

**Dependências:** UC-002, UC-004

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Criar projeto Go, configuração por ambiente, build, hot reload, health/live e ready, pool PostgreSQL e migrations vazias de negócio; estrutura modular e logs sem dados privados.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Compila e responde health; conexão DB válida; sem CRUD de domínio.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
