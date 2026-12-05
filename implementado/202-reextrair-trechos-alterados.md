# UC-202 — Reextrair trechos alterados

**Épico:** EXTRAÇÃO E INTELIGÊNCIA NARRATIVA  
**Release:** MVP  
**Dependências diretas:** UC-201, UC-170  
**Componentes:** AI Engine / Worker + Core API + contracts  
**Estado:** especificado, não implementado.

## Objetivo único
Processar apenas trechos modificados e dependências, preservar decisões autorais.

## Pré-condições e autorização
- Dependências concluídas e contratos existentes consultados.
- Identidade autenticada; Core verifica associação ativa, capacidade da operação e ACL do recurso. Para jobs, revalidar escopo na execução e na aplicação do resultado.
- Utilizar dados fictícios e ambiente Compose `bear-lore`.

## Contrato e dados
Operação proposta: `Job extraction.incremental`.

Versionar o contrato interno ou configuração correspondente; não criar endpoint público sem necessidade. Entrada e saída tipadas; incluir tenant autorizado, ID de job, versão da fonte e idempotência quando aplicável. Mock por padrão. O nome da rota é uma proposta: reconciliar com os contratos já existentes antes de codificar, sem duplicar operações. Persistir somente os dados necessários ao objetivo; migrations aditivas e reversibilidade documentada quando houver alteração de schema.

## Fluxo principal
1. Receber a ação ou evento descrito no objetivo e validar entrada e contexto.
2. Executar exclusivamente a operação `Job extraction.incremental`, respeitando as regras do objetivo.
3. Retornar ou persistir o resultado autorizado, com estado explícito; apresentar confirmação ou erro quando houver interface.
4. Registrar evidência da execução sem expor conteúdo privado.

## Fluxos alternativos
- Entrada inválida: rejeitar sem alteração parcial; indicar erro tratável.
- Recurso ausente ou não autorizado: negar sem revelar dados de outro tenant.
- Conflito de versão, falha externa ou repetição: preservar estado anterior e aplicar a política de idempotência/retry pertinente; não declarar sucesso falso.

## Critérios de aceite
- **Funcional:** Trecho intacto não gera novo job; rejeições anteriores não reaparecem sem mudança relevante.
- **Segurança:** executar cenário de acesso indevido quando aplicável, com dois usuários/workspaces fictícios; não confiar em IDs enviados pelo cliente.
- **Regressão:** funcionalidade predecessora continua utilizável; build, lint, tipos, contrato e migrations aplicáveis passam.
- **Custo:** nenhuma chamada paga por padrão; se houver IA, validar com fixture mock e registrar versão de skill/modelo.

## Entregáveis
Código e configuração estritamente necessários à operação; contrato/migration quando aplicável; evidência de validação funcional local; atualização do card e PR. Para interface, consultar layout Figma correspondente ou registrar ausência antes de criar novo padrão visual.

## Fora do escopo
Outras operações CRUD, novas skills, novos serviços, refatorações gerais, testes unitários, Tailwind e funcionalidades de casos posteriores. Não contratar infraestrutura nem executar ações externas pagas sem autorização.
