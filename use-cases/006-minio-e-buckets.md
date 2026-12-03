# UC-006 — MinIO e buckets

**Dependências:** UC-003

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Configurar MinIO, volume, credenciais de bootstrap e serviço, buckets privados artifacts/temporary/quarantine/backups e política de recursos públicos separada. Definir endpoint interno S3 e estratégia de URL assinada acessível pelo browser via proxy quando necessário.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Upload/download de fixture autorizado; acesso anônimo negado; persistência e assinatura verificadas.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
