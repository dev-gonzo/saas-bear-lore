# UC-023 — Integração jobs e callbacks

**Dependências:** UC-013, UC-022

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Configurar envio de job, correlação, estado durável técnico, idempotência, callback autenticado ao Core, retry limitado e isolamento de temporários. Não implementar pipeline literário.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Job fictício percorre fila e callback; duplicata não repete efeito; falha registrada e tenant validado.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
