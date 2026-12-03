# UC-009 — LiteLLM Gateway independente

**Dependências:** UC-003, UC-004

**Ator:** agente de desenvolvimento / responsável técnico.

## Objetivo e escopo
Configurar gateway, aliases de modelos, master key interna, mock/default sem credenciais externas, configuração de provedores OpenAI/Anthropic/Qwen desabilitada até opt-in. Banco próprio se necessário.

## Fluxo de execução
1. Ler AGENTS.md, contratos e resultados dos predecessores.
2. Registrar versões, configurações e decisões necessárias; implementar apenas o bootstrap/configuração previsto no escopo.
3. Configurar comunicação e permissões mínimas pertinentes ao caso, com variáveis de ambiente e documentação reproduzível.
4. Executar verificações técnicas aplicáveis sem testes unitários ou chamadas pagas.
5. Registrar evidências, limitações e atualizar card/PR.

## Critérios de aceite
Health e resposta mock estruturada; ausência de tráfego pago; configuração de live protegida.

## Entregáveis esperados
Configurações e documentação versionadas no repositório responsável, contratos quando aplicáveis, instruções de execução e evidências de validação.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
