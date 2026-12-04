# UC-038 — Definir papéis de workspace

**Épico:** IDENTIDADE E WORKSPACES  
**Release:** MVP  
**Dependências diretas:** UC-036  
**Componentes:** Core API  
**Estado:** implementado localmente; validações registradas em `docs/evidencias/UC-038.md`.

## Objetivo único
Definir OWNER, EDITOR, REVIEWER e VIEWER com matriz de capacidades.

## Pré-condições e autorização
- Dependências concluídas e contratos existentes consultados.
- Identidade autenticada; Core verifica associação ativa, capacidade da operação e ACL do recurso. Para jobs, revalidar escopo na execução e na aplicação do resultado.
- Utilizar dados fictícios e ambiente Compose `bear-lore`.

## Contrato e dados
Operação proposta: `Core: política RBAC`.

Versionar o contrato interno ou configuração correspondente; não criar endpoint público sem necessidade. O nome da rota é uma proposta: reconciliar com os contratos já existentes antes de codificar, sem duplicar operações. Persistir somente os dados necessários ao objetivo; migrations aditivas e reversibilidade documentada quando houver alteração de schema.

## Fluxo principal
1. Receber a ação ou evento descrito no objetivo e validar entrada e contexto.
2. Executar exclusivamente a operação `Core: política RBAC`, respeitando as regras do objetivo.
3. Retornar ou persistir o resultado autorizado, com estado explícito; apresentar confirmação ou erro quando houver interface.
4. Registrar evidência da execução sem expor conteúdo privado.

## Fluxos alternativos
- Entrada inválida: rejeitar sem alteração parcial; indicar erro tratável.
- Recurso ausente ou não autorizado: negar sem revelar dados de outro tenant.
- Conflito de versão, falha externa ou repetição: preservar estado anterior e aplicar a política de idempotência/retry pertinente; não declarar sucesso falso.

## Critérios de aceite
- **Funcional:** Operação sem capacidade é negada no Core mesmo com sessão válida.
- **Segurança:** executar cenário de acesso indevido quando aplicável, com dois usuários/workspaces fictícios; não confiar em IDs enviados pelo cliente.
- **Regressão:** funcionalidade predecessora continua utilizável; build, lint, tipos, contrato e migrations aplicáveis passam.
- **Custo:** nenhuma chamada paga por padrão; se houver IA, validar com fixture mock e registrar versão de skill/modelo.

## Entregáveis
Código e configuração estritamente necessários à operação; contrato/migration quando aplicável; evidência de validação funcional local; atualização do card e PR. Para interface, consultar layout Figma correspondente ou registrar ausência antes de criar novo padrão visual.

## Implementação

- Política interna em `core-api/internal/rbac` com os papéis `OWNER`, `EDITOR`, `REVIEWER` e `VIEWER` e suas capacidades explícitas.
- A migration `007_workspace_roles.sql` amplia a restrição de papéis de memberships sem modificar associações existentes.
- A operação já disponível de renomear workspace exige `workspace.rename` no Core; somente `OWNER` a possui. Não foi criado endpoint público novo.
- O schema `contracts/schemas/workspace-rbac.schema.json` versiona a forma da configuração interna e a decisão está registrada na ADR 0011.

## Fora do escopo
Outras operações CRUD, novas skills, novos serviços, refatorações gerais, testes unitários, Tailwind e funcionalidades de casos posteriores. Não contratar infraestrutura nem executar ações externas pagas sem autorização.
