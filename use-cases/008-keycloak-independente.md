# UC-008 — Keycloak independente

**Dependências:** UC-004, UC-007

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Configurar banco próprio, realm Bear Lore, cliente confidencial BFF, usuários fictícios, roles globais e SMTP local. Definir issuer público estável, discovery interno e redirects reservados; não depender do BFF ativo.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Realm inicializável; discovery/JWKS disponíveis; banco persistente; segredos fora do Git.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
