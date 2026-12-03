# UC-003 — Docker Compose base

**Dependências:** UC-001, UC-002

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Definir name: bear-lore, redes edge/internal, volumes, .env.example, scripts de bootstrap e shutdown, política de portas, health e logs. Reservar localhost:8080 para app e localhost:8081 para identidade (ou HTTPS local equivalente); registrar URLs públicas e internas.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Compose config válido; projeto único; nenhum segredo ou porta interna exposta por padrão.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
