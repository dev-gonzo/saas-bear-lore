# UC-004 — PostgreSQL e pgvector

**Dependências:** UC-003

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Configurar imagem compatível, volume, health, extensão vector no banco da aplicação, bancos lógicos app/keycloak e gateway se necessário, credenciais e papéis separados, ferramenta de migrations a validar.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Conexões com papéis próprios; extensão disponível; dados persistem após restart; papel runtime sem privilégios administrativos.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
