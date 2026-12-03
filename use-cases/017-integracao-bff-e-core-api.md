# UC-017 — Integração BFF e Core API

**Dependências:** UC-010, UC-011, UC-016

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Configurar clientes internos, identidade de serviço e propagação autenticada de identidade/tenant, autorização deny-by-default, correlação e timeouts. Apenas endpoint técnico protegido, sem CRUD.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Chamada autenticada funciona; ausência de credencial e contexto forjado rejeitados.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
