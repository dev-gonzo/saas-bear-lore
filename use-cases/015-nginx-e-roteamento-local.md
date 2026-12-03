# UC-015 — Nginx e roteamento local

**Dependências:** UC-008, UC-011, UC-014

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Configurar origem única SPA/BFF, rota /api e SSE sem buffering, host/porta pública de Keycloak, headers seguros e TLS local ou exceção HTTP documentada. Definir fallback SPA e limites de upload.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Browser acessa shell, health BFF e discovery; serviços internos não expostos; issuer coerente.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
