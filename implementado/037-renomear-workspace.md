# UC-037 — Renomear workspace

**Épico:** IDENTIDADE E WORKSPACES  
**Release:** MVP  
**Dependências diretas:** UC-036  
**Componentes:** Frontend / BFF / Core API / contracts  
**Estado:** implementado.

## Objetivo único
Alterar apenas nome com controle de versão.

## Pré-condições e autorização
- Dependências concluídas e contratos existentes consultados.
- Identidade autenticada; Core verifica associação ativa, capacidade da operação e ACL do recurso. Para jobs, revalidar escopo na execução e na aplicação do resultado.
- Utilizar dados fictícios e ambiente Compose `bear-lore`.

## Contrato e dados
Operação proposta: `PATCH /workspaces/{id}`.

Definir OpenAPI para a operação indicada; BFF expõe contrato de UI e Core valida regras. Usar erros padronizados, paginação quando aplicável e versão esperada em mutações concorrentes. O nome da rota é uma proposta: reconciliar com os contratos já existentes antes de codificar, sem duplicar operações. Persistir somente os dados necessários ao objetivo; migrations aditivas e reversibilidade documentada quando houver alteração de schema.

## Fluxo principal
1. Receber a ação ou evento descrito no objetivo e validar entrada e contexto.
2. Executar exclusivamente a operação `PATCH /workspaces/{id}`, respeitando as regras do objetivo.
3. Retornar ou persistir o resultado autorizado, com estado explícito; apresentar confirmação ou erro quando houver interface.
4. Registrar evidência da execução sem expor conteúdo privado.

## Fluxos alternativos
- Entrada inválida: rejeitar sem alteração parcial; indicar erro tratável.
- Recurso ausente ou não autorizado: negar sem revelar dados de outro tenant.
- Conflito de versão, falha externa ou repetição: preservar estado anterior e aplicar a política de idempotência/retry pertinente; não declarar sucesso falso.

## Critérios de aceite
- **Funcional:** Nome novo aparece na lista; membro sem permissão não altera.
- **Segurança:** executar cenário de acesso indevido quando aplicável, com dois usuários/workspaces fictícios; não confiar em IDs enviados pelo cliente.
- **Regressão:** funcionalidade predecessora continua utilizável; build, lint, tipos, contrato e migrations aplicáveis passam.
- **Custo:** nenhuma chamada paga por padrão; se houver IA, validar com fixture mock e registrar versão de skill/modelo.

## Entregáveis
Código e configuração estritamente necessários à operação; contrato/migration quando aplicável; evidência de validação funcional local; atualização do card e PR. Para interface, consultar layout Figma correspondente ou registrar ausência antes de criar novo padrão visual.

## Fora do escopo
Outras operações CRUD, novas skills, novos serviços, refatorações gerais, testes unitários, Tailwind e funcionalidades de casos posteriores. Não contratar infraestrutura nem executar ações externas pagas sem autorização.

## Implementação

- O BFF expõe `PATCH /api/workspaces/{id}` com sessão server-side e CSRF.
- O Core permite a alteração somente ao proprietário do workspace e com `expectedVersion` correspondente.
- A atualização incrementa a versão atomicamente; versões obsoletas recebem conflito sem modificar o nome.
- A SPA usa o modal acessível existente e atualiza a lista apenas após a resposta bem-sucedida.
