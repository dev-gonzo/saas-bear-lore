# UC-013 — Worker — bootstrap

**Dependências:** UC-005, UC-012

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Criar processo Celery no mesmo projeto Python, broker autenticado, configuração de filas, timeout/retry e tarefa técnica fictícia idempotente; sem dependência do Core para iniciar.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Worker recebe e conclui job fictício; reinício e erro controlado observáveis.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
