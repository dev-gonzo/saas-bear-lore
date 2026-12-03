# UC-016 — Integração OIDC e sessões

**Dependências:** UC-005, UC-008, UC-011, UC-015

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Conectar BFF ao Keycloak com Authorization Code + PKCE, callbacks, logout, cookies e sessão server-side, CSRF e validação issuer/audience. Configurar cliente de serviço para comunicação interna.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Login/logout de usuário fictício; sessão protegida; token não exposto ao SPA; requisição inválida rejeitada.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
