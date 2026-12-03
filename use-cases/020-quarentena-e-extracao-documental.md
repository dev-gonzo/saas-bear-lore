# UC-020 — Quarentena e extração documental

**Dependências:** UC-019

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Avaliar ClamAV e Apache Tika, configurar containers opcionais no mesmo Compose se aprovados, redes, limites de CPU/memória/tamanho e timeout; não disponibilizar arquivos sem validação.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Fixture benigna processável e arquivo de teste seguro de antivírus rejeitado se scanner habilitado; falha mantém quarentena.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
