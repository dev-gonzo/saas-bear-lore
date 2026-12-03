# UC-019 — Fundação Artifact Management

**Dependências:** UC-006, UC-010, UC-018

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Reservar módulo no Core e contratos de registro/versão/derivação/autorização; configurar cliente S3, prefixos, limites, quarentena, checksum e URLs curtas. Somente fixture técnica, sem CRUD de biblioteca.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Objeto fictício autorizado acessível; acesso cruzado negado; nenhuma credencial global no AI Engine.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
