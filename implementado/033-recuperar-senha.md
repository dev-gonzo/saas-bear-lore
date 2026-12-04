# UC-033 — Recuperar senha

**Épico:** IDENTIDADE E WORKSPACES  
**Release:** MVP  
**Dependências diretas:** UC-032  
**Componentes:** Keycloak / BFF  
**Estado:** implementado.

## Objetivo único
Usar fluxo nativo de recuperação com token temporário.

## Pré-condições e autorização
- Dependências concluídas e contratos existentes consultados.
- Fluxo público restrito do Keycloak, com proteção contra abuso e sem enumeração de contas.
- Utilizar dados fictícios e ambiente Compose `bear-lore`.

## Contrato e dados
Operação proposta: `Keycloak reset credentials`.

Versionar o contrato interno ou configuração correspondente; não criar endpoint público sem necessidade. O nome da rota é uma proposta: reconciliar com os contratos já existentes antes de codificar, sem duplicar operações. Persistir somente os dados necessários ao objetivo; migrations aditivas e reversibilidade documentada quando houver alteração de schema.

## Fluxo principal
1. Receber a ação ou evento descrito no objetivo e validar entrada e contexto.
2. Executar exclusivamente a operação `Keycloak reset credentials`, respeitando as regras do objetivo.
3. Retornar ou persistir o resultado autorizado, com estado explícito; apresentar confirmação ou erro quando houver interface.
4. Registrar evidência da execução sem expor conteúdo privado.

## Fluxos alternativos
- Entrada inválida: rejeitar sem alteração parcial; indicar erro tratável.
- Recurso ausente ou não autorizado: negar sem revelar dados de outro tenant.
- Conflito de versão, falha externa ou repetição: preservar estado anterior e aplicar a política de idempotência/retry pertinente; não declarar sucesso falso.

## Critérios de aceite
- **Funcional:** Link expirado falha; senha anterior deixa de autenticar.
- **Segurança:** executar cenário de acesso indevido quando aplicável, com dois usuários/workspaces fictícios; não confiar em IDs enviados pelo cliente.
- **Regressão:** funcionalidade predecessora continua utilizável; build, lint, tipos, contrato e migrations aplicáveis passam.
- **Custo:** nenhuma chamada paga por padrão; se houver IA, validar com fixture mock e registrar versão de skill/modelo.

## Entregáveis
Código e configuração estritamente necessários à operação; contrato/migration quando aplicável; evidência de validação funcional local; atualização do card e PR. Para interface, consultar layout Figma correspondente ou registrar ausência antes de criar novo padrão visual.

## Fora do escopo
Outras operações CRUD, novas skills, novos serviços, refatorações gerais, testes unitários, Tailwind e funcionalidades de casos posteriores. Não contratar infraestrutura nem executar ações externas pagas sem autorização.

## Implementação
- `GET /auth/recover` encaminha ao fluxo de redefinição do Keycloak.
- O Keycloak entrega e-mails no Mailpit local, acessível pelo proxy em `/mailpit/`.
