# UC-287 — Implantar Playwright e cobertura de regressão funcional

- Prioridade: P0
- Épico: Qualidade e validação funcional
- Estado: Especificado
- Execução: próximo UC obrigatório, P0 bloqueante, antes de qualquer outro UC pendente, independentemente da numeração. Preservar IDs; verificar dependências reais e registrar impedimentos.
- Dependências diretas: UC-029, UC-048 (e disponibilidade dos demais UCs implementados na matriz abaixo)
- Componentes: frontend Angular, BFF, Core API, AI Engine, Worker, infraestrutura, GitHub Actions
- Ambiente: Docker Compose `bear-lore`

## 1. Objetivo único

Estabelecer uma suíte automatizada de regressão funcional com Playwright Test e TypeScript, cobrindo o comportamento já entregue, sem criar funcionalidades de negócio ou testes unitários. A cobertura deve evoluir junto com os próximos UCs.

## 2. Pré-condições e levantamento obrigatório

Ler AGENTS.md, backlog vigente, especificações dos UCs implementados, contratos OpenAPI, Compose e workflows reais. Conferir o estado no código e atualizar a matriz de cobertura antes de escrever testes. Os 44 UCs abaixo representam o snapshot do CSV fornecido, não uma auditoria do código. Incluir também qualquer UC concluído posteriormente. Não presumir rotas, seletores, papéis, portas ou respostas. Usar SeaweedFS conforme o backlog atual; conferir a configuração real. Se houver divergência entre especificação e implementação, registrar evidência e bloqueio; não inventar funcionalidade nem alterar regra de negócio neste UC.

## 3. Estrutura e configuração

Criar uma suíte central no repositório de infraestrutura (ou local equivalente já estabelecido, documentando a decisão), com package.json, lockfile e versão fixa de @playwright/test. Usar imagem oficial Playwright com versão correspondente à dependência, serviço `playwright` no mesmo Compose, perfil opcional `e2e`, sem porta pública, com acesso ao Nginx e serviços internos autorizados. Configurar baseURL real, Chromium inicialmente, timeouts explícitos, retries limitados no CI, trace na primeira repetição, screenshot em falha e relatórios HTML e JUnit. Não criar outro projeto Compose. Separar configuração e fixtures de testes UI, API e infraestrutura. Exemplo de estrutura:

```text
e2e/
  package.json
  package-lock.json
  playwright.config.ts
  fixtures/
  tests/ui/
  tests/api/
  tests/infra/
  coverage-matrix.md
  README.md
```

Comando alvo (ajustar ao Compose existente): `docker compose -p bear-lore --profile e2e run --rm playwright`. Documentar execução completa, por domínio e por UC. Usar `--grep UC-xxx` ou tags equivalentes. Integrar GitHub Actions com instalação reproduzível, inicialização dos serviços, espera por readiness, execução, publicação de relatórios mesmo em falha e encerramento dos recursos efêmeros. Nunca executar testes destrutivos contra produção. Não tornar CI dependente de APIs pagas.

## 4. Dados e segurança

Usar contas sintéticas A e B, workspaces separados e um membro convidado, com papéis reais da aplicação. Criar dados via fluxos ou APIs autorizadas, usar identificadores únicos por execução e limpar somente dados de teste. Exercitar autenticação OIDC real via Keycloak e e-mails via Mailpit. Reutilizar storageState somente por papel/conta, em arquivos ignorados pelo Git. Não compartilhar sessões entre usuários. Validar negação de acesso cruzado pela UI e diretamente pela API, inclusive IDs conhecidos, artefatos, URLs assinadas e jobs quando disponíveis. Não expor segredos, cookies ou manuscritos em traces/relatórios. Usar arquivos sintéticos e mock determinístico de IA; sem fallback externo pago. Não desabilitar CSRF, RLS ou autorização para facilitar testes.

## 5. Matriz inicial obrigatória

Cada linha deve ter referência ao teste automatizado ou evidência de validação técnica, resultado e eventual bloqueio. UI = navegador; API = Playwright request; Infra = smoke/checagem de configuração, build ou CI. Governança e configuração não são fluxos de usuário: não fabricar testes E2E para elas.

| UC | Validação mínima | Tipo |
|---|---|---|
| UC-001 — Governança e repositórios | Repositórios e convenções de governança documentados | Infra |
| UC-002 — Contratos e convenções | Contratos existentes válidos e compatíveis | Infra |
| UC-003 — Docker Compose base | Compose válido; serviços iniciam e ficam prontos | Infra |
| UC-004 — PostgreSQL e pgvector | Conexão e extensão vector disponíveis | Infra |
| UC-005 — Redis | Conexão Redis e operação efêmera isolada | Infra |
| UC-006 — SeaweedFS e buckets | SeaweedFS: escrita/leitura privada de objeto sintético | Infra |
| UC-007 — Mailpit local | Entrega e leitura de e-mail sintético | Infra |
| UC-008 — Keycloak independente | Discovery OIDC e realm configurado | Infra |
| UC-009 — LiteLLM Gateway independente | Gateway disponível; modelo mock sem cobrança | Infra |
| UC-010 — Core API — bootstrap | Health/readiness Core API | Infra |
| UC-011 — BFF — bootstrap | Health/readiness BFF | Infra |
| UC-012 — AI Engine — bootstrap | Health/readiness AI Engine | Infra |
| UC-013 — Worker — bootstrap | Worker consome job sintético | Infra |
| UC-014 — Frontend — bootstrap | SPA carrega sem erro fatal | UI/API |
| UC-015 — Nginx e roteamento local | Roteamento público e bloqueio de serviços internos | Infra |
| UC-016 — Integração OIDC e sessões | Login real, sessão, rejeição sem autenticação e CSRF | UI/API |
| UC-017 — Integração BFF e Core API | Chamada BFF/Core autorizada e erro propagado | API |
| UC-018 — Fundação multi-tenant | Isolamento entre tenants A/B, inclusive acesso direto por ID | API |
| UC-019 — Fundação Artifact Management | Registro e acesso privado a artefato; negar acesso cruzado | API |
| UC-020 — Quarentena e extração documental | Quarentena e extração de documento sintético; rejeição conforme contrato | API |
| UC-021 — Integração AI Engine e Gateway | AI Engine chama gateway mock e trata falha | API |
| UC-022 — Integração Core, BFF e AI Engine | Fluxo integrado BFF/Core/AI com mock e autorização | API |
| UC-023 — Integração jobs e callbacks | Job, callback autorizado e rejeição de callback inválido conforme contrato | API |
| UC-028 — CI/CD e configuração DigitalOcean | Workflow CI e configuração de deploy validados sem publicar | Infra |
| UC-029 — Homologação da fundação | Smoke integrado da fundação | Infra |
| UC-030 — Consultar perfil autenticado | Perfil corresponde à conta autenticada | UI/API |
| UC-031 — Encerrar sessão | Logout invalida sessão e bloqueia rota protegida | UI/API |
| UC-032 — Cadastrar conta | Cadastro válido e rejeição de duplicidade conforme contrato | UI/API |
| UC-033 — Recuperar senha | Recuperação por Mailpit e redefinição; token inválido rejeitado | UI/API |
| UC-034 — Criar workspace pessoal | Criação de workspace pessoal e associação ao titular | UI/API |
| UC-035 — Listar workspaces | Listagem contém apenas workspaces autorizados | UI/API |
| UC-036 — Selecionar workspace ativo | Troca de workspace altera contexto sem vazamento | UI/API |
| UC-037 — Renomear workspace | Renomear e verificar persistência; negar sem permissão | UI/API |
| UC-038 — Definir papéis de workspace | Papéis definidos e permissões efetivas conforme contrato | UI/API |
| UC-039 — Convidar membro | Convite autorizado e entrega de e-mail | UI/API |
| UC-040 — Aceitar convite | Aceite associa membro correto; convite inválido rejeitado | UI/API |
| UC-041 — Listar membros | Listar membros apenas com acesso permitido | UI/API |
| UC-042 — Alterar papel de membro | Alterar papel e verificar efeito nas permissões | UI/API |
| UC-043 — Revogar membro | Revogar membro e impedir novos acessos | UI/API |
| UC-044 — Exibir navegação do workspace | Navegação corresponde ao workspace e permissões | UI/API |
| UC-045 — Selecionar idioma da interface | Trocar idioma e verificar comportamento previsto | UI/API |
| UC-046 — Selecionar tema visual | Trocar tema e verificar comportamento previsto | UI/API |
| UC-047 — Criar universo literário | Criar universo no workspace correto; negar criação não autorizada | UI/API |
| UC-048 — Listar universos | Listar universos do workspace; excluir dados de outro tenant | UI/API |

## 6. Regras de implementação

Usar locators por role, label ou data-testid estável quando necessário; evitar sleeps fixos, seletores frágeis e dependência da ordem dos testes. Usar assertions com espera automática. Testar sucesso, entrada inválida e acesso negado quando aplicáveis ao contrato existente. Não duplicar todos os cenários em UI e API: escolher a camada que comprova o comportamento e reservar UI para jornadas críticas. Configurar Playwright MCP para inspeção pelos agentes, caso disponível no ambiente; documentar setup e não confundir MCP com o executor automatizado. A indisponibilidade do MCP não impede a execução da suíte.

## 7. Critérios de aceite

- [ ] Suíte instalada, versionada e executável no Compose bear-lore por comando documentado.
- [ ] Todos os UCs implementados no backlog vigente mapeados, incluindo os 44 do snapshot; nenhum omitido silenciosamente.
- [ ] Cada comportamento funcional existente possui teste executável; itens técnicos possuem smoke ou evidência de validação apropriada.
- [ ] Jornadas de autenticação, recuperação, workspace, membros, permissões, universos e isolamento cruzado executadas com dados sintéticos.
- [ ] Integrações de artefatos, IA e jobs já existentes verificadas sem chamadas pagas.
- [ ] Execução completa reproduzível em duas rodadas consecutivas, sem dependência de dados de usuários reais.
- [ ] Relatórios HTML/JUnit e evidências de falha disponíveis; CI retorna erro em regressão.
- [ ] Falhas reais, lacunas e casos bloqueados registrados com UC, motivo e evidência; não marcar cobertura como concluída enquanto houver lacunas obrigatórias.
- [ ] AGENTS.md atualizado: cada novo UC funcional deve acrescentar ou atualizar testes de regressão pertinentes e executar a suíte afetada; suíte completa no CI antes do merge; regra aplicável também aos UCs já especificados e pendentes, sem cards posteriores de testes.
- [ ] Nenhum teste unitário, nenhuma funcionalidade futura e nenhum recurso de produção criado.

## 8. Entregáveis

Configuração Playwright, fixtures, testes, perfil Compose, workflow CI, documentação de execução, matriz UC → cenário → arquivo → resultado, relatório da execução e atualização do AGENTS.md. Registrar no card arquivos alterados, decisões, comandos, resultados e bloqueios. Não declarar percentual de cobertura de código: medir cobertura de UCs e critérios funcionais separadamente.

## 9. Fora do escopo

Testes unitários, carga, pentest, cobertura de código, snapshots visuais extensivos, outros navegadores nesta primeira entrega, implementação de UCs pendentes, correção de bugs de negócio sem autorização e publicação na DigitalOcean. Abrir cards separados para defeitos encontrados. Este UC tem uma única entrega transversal: infraestrutura e baseline de regressão funcional.
