# UC-027 — Observabilidade e backups

**Dependências:** UC-004, UC-005, UC-006, UC-008, UC-023

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Definir logs estruturados, correlação, métricas de serviços e IA, retenção, backup PostgreSQL/objetos e restauração local; avaliar OpenTelemetry/Langfuse sem registrar conteúdo privado.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Backup fictício restaurado em destino isolado; logs não contêm tokens ou texto privado; falhas visíveis.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
