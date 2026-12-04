# UC-028 — CI/CD e configuração DigitalOcean

**Dependências:** UC-001, UC-002, UC-025, UC-027

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Configurar workflows de build/lint/contratos/migrations e smoke checks; documentar imagens, registry, App Platform, Droplets, Managed DB, Spaces, VPC, DNS e secrets. Terraform apenas configuração planejada, sem apply.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Workflows verificáveis; matriz local/produção e rollback documentados; nenhum recurso cloud contratado.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
