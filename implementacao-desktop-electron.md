# Plano Hiperdetalhado — Encapsulamento Desktop (Electron) do Bear Lore

> **Objetivo:** Migrar definitivamente o Bear Lore (`f:\_projeto\Ferramenta Para Escritor\bear-lore`) para uma aplicação **100% Desktop (Electron + Angular)** auto-contida, **sem versão Web e sem `compose.yaml`**, usando como referência estrutural `F:\_projeto\bear-lore` (`bear-lore-interface`), mantendo o **PostgreSQL 16 + `pgvector`** encapsulado localmente e o **Ollama embutido com toggle**.

---

## 1. Diagnóstico Comparativo: Referência vs. Projeto Atual

### 1.1. O que a referência (`F:\_projeto\bear-lore`) faz
Na referência, o pacote `bear-lore-interface` atua como **host desktop e orquestrador**:
- **Frontend:** Angular empacotado com `ng build` e carregado dentro de uma `BrowserWindow` do Electron (`electron/main.cjs`).
- **Ponte IPC:** `electron/preload.cjs` expõe `window.bearLore` via `contextBridge` (controles de janela, diálogos nativos de workspace/arquivos e `runtime.getStatus()`).
- **Build de binários (`scripts/sync-binaries.cjs`):** Compila os serviços Go (`bear-lore-core` e `bear-lore-api`) com `GOOS`/`GOARCH` para `resources/bin/{platform}-{arch}/` e gera um `manifest.json`.
- **Descoberta de portas (`READY` protocol):** Cada processo filho recebe uma porta preferida (ou `0` para porta dinâmica) e imprime uma linha `READY` JSON/texto no `stdout`. O `main.cjs` lê o `stdout`, extrai a URL real e repassa para os demais serviços e para o Angular.
- **Ollama:** Não é embutido no instalador; o `main.cjs` detecta `ollama` no `PATH` ou em caminhos padrão do Windows (`%LOCALAPPDATA%\Programs\Ollama\ollama.exe`, `Program Files`), inicia `ollama serve` se necessário e expõe o link de download caso não exista.
- **Banco na referência:** Usava SQLite local (`.bear-lore/index.sqlite`, `ui.sqlite`) + OpenSearch.

### 1.2. O que o projeto atual (`compose.yaml`) possui
O projeto atual é uma arquitetura **SaaS multi-serviço** com 13+ serviços no `compose.yaml`:
- **Aplicação própria:**
  - `frontend` (Angular 20, `frontend/package.json`)
  - `bff` (Go 1.26, `bff/cmd/bff/main.go`)
  - `core-api` (Go 1.26 + `pgx/v5`, `core-api/cmd/core-api/main.go`, 39 migrations SQL em `core-api/migrations/`)
  - `ai-engine` (Python 3.13 + FastAPI, `ai-engine/app/main.py`)
  - `worker` (Celery rodando o mesmo código de `ai-engine/app/worker.py`)
- **Infraestrutura e serviços auxiliares:**
  - `postgres` (`pgvector/pgvector:0.8.0-pg16`, inicializado por `infrastructure/postgres/init/00-databases-and-roles.sh`)
  - `redis` (sessões do BFF no DB `1` + broker/backend do Celery no DB `0`)
  - `seaweedfs` (S3 local para artefatos, acessado por `core-api/internal/storage/s3.go`)
  - `keycloak` + `mailpit` (autenticação OIDC e SMTP local)
  - `litellm` (gateway proxy de LLMs)
  - `ollama` (modelos locais e embeddings `nomic-embed-text:v1.5`)
  - `languagetool` (JVM, revisão ortográfica/gramatical)
  - `clamav` e `tika` (profile `document-security`, opcionais)
  - `nginx` (proxy reverso unificando SPA, BFF e Keycloak)

---

## 2. Estratégia de Migração Desktop-Only: Mapeamento Serviço a Serviço

Como **não haverá mais versão Web nem `compose.yaml`**, não é necessário manter código *dual-mode* (SaaS vs. Desktop). Podemos **remover definitivamente** toda a infraestrutura de nuvem/containers (`compose.yaml`, `infrastructure/`, Keycloak, Redis, SeaweedFS, Nginx, Mailpit, Celery) e deixar o Electron orquestrando apenas **4 processos leves locais** (+ Ollama sob demanda):

| Componente no `compose.yaml` antigo | Destino na Arquitetura Desktop | Ação no Código |
|---|---|---|
| **`postgres` (`pg16` + `pgvector`)** | **Embutido como binário portável** | Binários portáveis do PostgreSQL 16 + `vector.dll`/`vector.so` gerenciados pelo `electron/postgres.cjs`. |
| **`core-api` (Go)** | **Binário nativo embutido** | Compilado para `resources/bin/{platform}-{arch}/core-api(.exe)`. |
| **`bff` (Go)** | **Binário nativo embutido** | Compilado para `resources/bin/{platform}-{arch}/bff(.exe)`. |
| **`frontend` (Angular 20)** | **Estáticos no Electron** | `ng build` servido pelo `bff` local ou `win.loadFile(...)`, sem login e sem Home. |
| **`ai-engine` + `worker` (Python)** | **Processo único Python embutido** | Remover Celery; executar tarefas em background in-process (`asyncio`/threads/tabela no Postgres). |
| **`litellm` (container)** | **Embutido como lib Python no `ai-engine`** | Usar SDK Python `litellm` (ou chamadas HTTP diretas a OpenRouter/Ollama) dentro do `ai-engine`. |
| **`seaweedfs` (S3)** | **Substituído por storage em disco** | Substituir `core-api/internal/storage/s3.go` por implementação local salvando em `<userData>/artifacts/`. |
| **`redis`** | **Removido** | Sessões do BFF em memória/arquivo local; sem broker Celery. |
| **`keycloak` + `mailpit`** | **Removidos (sem Login)** | App desktop single-user com contexto/tenant local automático no `bff` e `core-api`. |
| **`nginx`** | **Removido** | O Electron carrega o Angular diretamente apontando para `http://127.0.0.1:<BFF_PORT>`. |
| **`ollama`** | **Embutido + ativável/desativável pelo usuário** | Binário em `resources/ollama/{platform}-{arch}/` com modelos em `<userData>/ollama-models/`. Toggle nas configurações ativa/desativa `ollama serve`. |
| **`languagetool`** | **Revisor local empacotado** | LanguageTool standalone + runtime Java 17 incluídos no instalador; Electron inicia antes do Core API, fornece a URL local e encerra o processo no fechamento. |
| **`clamav` / `tika`** | **Removidos do core** | `SCANNER_UNAVAILABLE` já é tratado; não entram no escopo desktop atual. |
| **`compose.yaml` e `infrastructure/`** | **Removidos do repositório** | Substituídos por `desktop/` (scripts de build e orquestração Electron). |

---

## 3. Arquitetura de Diretórios Proposta

Recomenda-se criar uma pasta `desktop/` na raiz do repositório e remover `compose.yaml` e `infrastructure/` após a migração:

```text
bear-lore/
├── ai-engine/
├── bff/
├── contracts/
├── core-api/
├── frontend/
└── desktop/                      # Orquestrador Electron (substitui compose.yaml e infrastructure/)
    ├── package.json              # Electron, electron-builder, concurrently, wait-on
    ├── electron-builder.yml      # Empacotamento Windows (.exe/NSIS) e Linux (AppImage/deb)
    ├── electron/
    │   ├── main.cjs              # Ciclo de vida do app, janela e orquestração
    │   ├── preload.cjs           # contextBridge (window.bearLore)
    │   ├── postgres.cjs          # Gerenciador do PostgreSQL 16 + pgvector portável
    │   ├── ollama.cjs            # Gerenciador do Ollama embutido (start/stop sob demanda via toggle)
    │   ├── languagetool.cjs      # Inicia, aguarda e encerra o revisor local empacotado
    │   ├── processes.cjs         # Spawn/READY/health/shutdown de core-api, bff, ai-engine
    │   ├── ports.cjs             # Alocação segura de portas livres em 127.0.0.1
    │   └── paths.cjs             # Resolução de userData, pgdata, artifacts, logs, binários
    ├── scripts/
    │   ├── sync-binaries.cjs     # Compila core-api + bff (Go) para resources/bin/{platform}-{arch}
    │   ├── sync-postgres.cjs     # Baixa/valida binários portáveis do PG16 + pgvector
    │   ├── sync-ollama.cjs       # Baixa/valida binário portável do Ollama
    │   ├── sync-languagetool.cjs # Baixa versões fixas, verifica SHA-256 e prepara LanguageTool + Temurin
    │   ├── sync-ai-engine.cjs    # Empacota ai-engine (Python embeddable / PyInstaller)
    │   └── build-all.cjs         # Pipeline completo: binaries + postgres + ollama + ai-engine + frontend
    └── resources/                # Ignorado no Git (populado pelos scripts sync-*)
        ├── bin/{platform}-{arch}/
        │   ├── core-api(.exe)
        │   ├── bff(.exe)
        │   ├── ai-engine(.exe)   # ou pasta python-embed/
        │   └── manifest.json
        ├── ollama/{platform}-{arch}/
        │   └── ollama(.exe)      # + libs CUDA/ROCm se aplicável
        ├── languagetool/{platform}-{arch}/
        │   ├── LanguageTool-6.6/ # servidor HTTP e regras de revisão
        │   └── jre/              # runtime Temurin 17 embutido
        └── postgres/{platform}-{arch}/
            ├── bin/              # initdb, pg_ctl, postgres, psql, pg_isready
            ├── lib/              # DLLs / .so do Postgres + vector.dll / vector.so
            └── share/            # extension/vector.control, vector--*.sql, timezone, etc.
```

---

## 4. Encapsulamento do PostgreSQL 16 + `pgvector` (Passo a Passo)

Este é o componente mais crítico do encapsulamento. O objetivo é rodar um cluster PostgreSQL 16 real, isolado, sem privilégios de administrador e sem conflitar com qualquer PostgreSQL já instalado na máquina do usuário.

### 4.1. Obtenção e Estrutura dos Binários Portáveis
Não usar instaladores (`.msi`/`.exe`). Usar apenas arquivos binários portáveis:
1. **Windows (`win32-x64`):**
   - Extrair o pacote oficial *PostgreSQL 16.x Windows x86-64 binaries zip* (EDB) apenas com `bin/`, `lib/` e `share/`.
   - Remover ferramentas desnecessárias para reduzir tamanho (ex.: `pgAdmin`, `stackbuilder`, `include/`, símbolos `.pdb`), mantendo obrigatoriamente:
     - `bin/initdb.exe`, `bin/pg_ctl.exe`, `bin/postgres.exe`, `bin/psql.exe`, `bin/pg_isready.exe` e todas as DLLs em `bin/` (`libpq.dll`, `libssl-*.dll`, `libcrypto-*.dll`, `zlib*.dll`, etc.).
   - Adicionar **pgvector 0.8.0** compilado para PostgreSQL 16 (Win64):
     - `lib/vector.dll`
     - `share/extension/vector.control` e `share/extension/vector--*.sql`
2. **Linux (`linux-x64`):**
   - Mesma estrutura (`bin/`, `lib/`, `share/`) com `vector.so` em `lib/`. Garantir `RPATH` ou `LD_LIBRARY_PATH` apontando para `resources/postgres/linux-x64/lib`.

> **Tamanho estimado:** PostgreSQL 16 enxuto + `pgvector` ocupa cerca de **60–90 MB** compactado (muito menor que uma imagem Docker ou JVM).

### 4.2. Inicialização do Cluster (`PGDATA`)
O `electron/postgres.cjs` deve gerenciar o ciclo completo:

1. **Local do `PGDATA`:**
   - Padrão global: `path.join(app.getPath('userData'), 'pgdata')` (ex.: `%APPDATA%\Bear Lore\pgdata`).
   - *(Opcional se houver múltiplos cofres no futuro)*: `.bear-lore/pgdata` dentro da pasta do workspace, exatamente como a referência faz com `.bear-lore/`.
   - **Atenção no Windows:** Se `app.getPath('userData')` tiver espaços ou acentos no nome do usuário Windows, **sempre** passar caminhos entre aspas/array de argumentos no `spawn` (`shell: false`) e usar encoding `UTF8` explícito.

2. **Primeiro boot (`initdb`):**
   - Verificar se existe `path.join(pgDataDir, 'PG_VERSION')`.
   - Se **não existir**, executar:
     ```text
     initdb -D <pgDataDir> -U postgres -E UTF8 --locale=C -A trust
     ```
     *(No Windows, `--locale=C` evita erros de collation com nomes de locale do sistema operacional; `trust` em `127.0.0.1` evita gerenciar senha fixa em arquivo no primeiro boot, ou pode-se usar `scram-sha-256` com senha aleatória gerada no primeiro boot e salva com `safeStorage` do Electron).*

3. **Ajuste de `postgresql.conf` para Desktop:**
   Após o `initdb`, anexar/sobrescrever configurações no final de `postgresql.conf`:
   ```ini
   listen_addresses = '127.0.0.1'
   max_connections = 30
   shared_buffers = 128MB
   work_mem = 8MB
   maintenance_work_mem = 64MB
   wal_level = minimal
   max_wal_senders = 0
   fsync = on
   synchronous_commit = on
   logging_collector = off
   ```
   Isso mantém o consumo de RAM do Postgres baixo (~50–150 MB) em máquinas de escritores, sem abrir porta na rede externa.

### 4.3. Porta Dinâmica e Tratamento de Crash (`postmaster.pid`)
1. **Recuperação de encerramento abrupto:**
   - Antes de iniciar o Postgres, verificar se `path.join(pgDataDir, 'postmaster.pid')` existe.
   - Ler o PID na primeira linha do arquivo; se o processo com aquele PID não estiver vivo (ou não for `postgres.exe`), remover o `postmaster.pid` órfão antes de chamar `pg_ctl start` (ou deixar o `pg_ctl` validar, removendo apenas se travar).
2. **Alocação de porta em faixa dedicada (sem conflito com `5432`):**
   - Nunca usar a porta convencional `5432`. O `electron/ports.cjs` tenta primeiro a porta dedicada da faixa isolada do Bear Lore Desktop (`54640` para Postgres) e, se ocupada, faz fallback automático para porta dinâmica livre em `127.0.0.1:0` via `net.createServer()`.
3. **Subida do servidor:**
   ```text
   pg_ctl -D <pgDataDir> -l <logDir>/postgres.log -o "-p <PORT> -h 127.0.0.1" -w start
   ```
   - Aguardar `pg_isready -h 127.0.0.1 -p <PORT> -U postgres` retornar código `0`.

### 4.4. Bootstrap de Bancos, Roles e `pgvector`
Na primeira inicialização (ou de forma idempotente em todo boot), executar o equivalente ao `infrastructure/postgres/init/00-databases-and-roles.sh` usando `psql`:
1. Criar a role `bear_lore_runtime` (conforme esperado pelas migrations de RLS e `00-databases-and-roles.sh`: `GRANT USAGE ON SCHEMA public TO bear_lore_runtime;`).
2. Criar o banco `bear_lore` com owner `bear_lore_runtime` (ou `app_user`).
3. Conectar no banco `bear_lore` e rodar:
   ```sql
   CREATE EXTENSION IF NOT EXISTS vector;
   ```
4. **Migrations:** As 39 migrations em `core-api/migrations/` (`001_tenant_foundation.sql` até `039_author_references_and_notes.sql`) passam a ser aplicadas automaticamente pelo próprio `core-api` no startup (ou por um runner embutido no `core-api` usando `//go:embed migrations/*.sql`), garantindo que atualizações futuras do app desktop atualizem o schema do usuário automaticamente.

### 4.5. Shutdown Limpo no Electron
No `electron/main.cjs`:
- Interceptar `app.on('before-quit', ...)` e `process.on('SIGINT'/'SIGTERM')`.
- Ordem inversa de encerramento:
  1. Encerrar `bff`, `ai-engine`, `core-api` (SIGTERM / `taskkill` controlado).
  2. Executar `pg_ctl -D <pgDataDir> -m fast -w stop` com timeout (ex.: 10s).
  3. Só permitir `app.exit(0)` após o Postgres confirmar parada, evitando corrupção de WAL.

---

## 5. Simplificações Diretas nos Serviços (Desktop-Only)

Como não haverá mais versão Web nem `compose.yaml`, os serviços podem ser simplificados diretamente para execução local (removendo OIDC/Keycloak, Redis, S3 e Celery).

### 5.1. `core-api` (Go)
Atualmente em `core-api/cmd/core-api/main.go` e `core-api/internal/config/config.go`:
1. **Porta dinâmica + linha `READY`:**
   - Permitir `CORE_API_PORT=0` (em `config.go`, hoje valida `parsed < 1`).
   - Usar `net.Listen("tcp", cfg.HTTPAddress())` antes de `server.Serve(ln)` para capturar a porta real alocada (`ln.Addr().(*net.TCPAddr).Port`) e imprimir no `stdout`:
     ```json
     BEAR_LORE_CORE_READY {"service":"core-api","url":"http://127.0.0.1:<PORT>"}
     ```
2. **Remoção completa da autenticação (sem Keycloak e sem token):**
   - Apagar `auth.NewServiceVerifier` / OIDC JWKS do Keycloak.
   - O `core-api` assume diretamente o contexto local padrão (`tenant_id` e `subject` locais) para manter o **RLS do PostgreSQL** funcionando sem exigir login ou tokens de sessão.
3. **Storage de artefatos em disco (`core-api/internal/storage`):**
   - Substituir `core-api/internal/storage/s3.go` (SeaweedFS) por `local.go` salvando/lendo arquivos diretamente em `CORE_API_LOCAL_STORAGE_DIR` (`<userData>/artifacts`).
4. **Migrations embarcadas:**
   - Embutir `core-api/migrations/*.sql` via `embed.FS` e aplicar migrations pendentes automaticamente no startup.

### 5.2. `bff` (Go)
Atualmente em `bff/cmd/bff/main.go` e `bff/internal/config/config.go`:
1. **Porta dinâmica + linha `READY`:**
   - Permitir `BFF_PORT=0` e imprimir no `stdout`:
     ```json
     BEAR_LORE_BFF_READY {"service":"bff","url":"http://127.0.0.1:<PORT>"}
     ```
2. **Remoção completa de Login, Keycloak e Redis:**
   - Apagar toda a implementação de autenticação (`go-oidc/v3`, `oauth2`, `go-redis`, session store, cookies de sessão e rotas `/auth/login`, `/auth/register`, `/auth/logout`, `/auth/callback`).
   - Não há sessão nem identificador de modo desktop: o `bff` apenas repassa as requisições da UI para `core-api` e `ai-engine` com o contexto local padrão (`BFF_TECHNICAL_TENANT_ID`).
   - **Servir o `frontend`:** o `bff` serve os estáticos de `dist/frontend/browser` em `http://127.0.0.1:<BFF_PORT>/` e a API em `/api/...`, permitindo que o Electron faça apenas `win.loadURL("http://127.0.0.1:<BFF_PORT>/")` sem `file://` ou CORS.

### 5.3. `ai-engine` (Python — unificado sem `worker`/Celery)
Atualmente em `ai-engine/app/main.py`, `ai-engine/app/config.py` e `ai-engine/app/worker.py`:
1. **Execução in-process (sem Redis e sem Celery):**
   - Remover `celery` e `redis` do `pyproject.toml`.
   - Substituir `.delay(...)` em `main.py` por um dispatcher in-process (`BackgroundTasks` do FastAPI ou `ThreadPoolExecutor`) executando os pipelines de `worker.py` diretamente.
   - Remover a chamada ao Keycloak em `_worker_token()` e autenticar callbacks para `WORKER_CORE_CALLBACK_URL` com a chave local (`CONTEXTUALIZATION_SYSTEM_KEY`).
2. **Eliminação do container `litellm`:**
   - Usar a biblioteca Python `litellm` diretamente (ou chamadas HTTP diretas a OpenRouter/OpenAI/Ollama no `gateway.py`).
   - Chaves de API são configuradas na UI e salvas localmente com `electron.safeStorage`.
3. **Porta dinâmica + linha `READY`:**
   - Subir `uvicorn` na porta `0` (ou porta livre passada pelo Electron `--port <PORT>`) e imprimir `BEAR_LORE_AI_READY {"service":"ai-engine","url":"http://127.0.0.1:<PORT>"}`.
4. **Empacotamento Python:**
   - **Opção 1 (mais limpa para Windows/Linux):** PyInstaller (`--onedir`) gerando `resources/bin/{platform}-{arch}/ai-engine/` com executável único `ai-engine.exe` + dependências empacotadas.
   - **Opção 2:** Python Embeddable + `.venv` pré-resolvido via `uv`.
5. **Ollama embutido com toggle (Ativar / Desativar):**
   - O Electron empacota o binário oficial do Ollama em `resources/ollama/{platform}-{arch}/` e define:
     - `OLLAMA_MODELS=<userData>/ollama-models` (para que os modelos baixados fiquem isolados dos dados do sistema e persistam entre atualizações do app).
     - `OLLAMA_HOST=127.0.0.1:<OLLAMA_PORT>` (porta dinâmica livre para não conflitar com um Ollama já instalado no host).
   - **Controle pelo usuário:** uma preferência persistida (ex.: `ollamaEnabled: boolean` em `<userData>/config/settings.json`) permite ativar ou desativar o Ollama embutido diretamente pela UI via IPC (`window.bearLore.ollama.setEnabled(enabled)`):
     - **Ativado:** no boot (ou imediatamente ao ativar na UI), o `electron/ollama.cjs` inicia `ollama serve`, aguarda `/api/tags`, baixa os modelos padrão configurados (ex.: `nomic-embed-text:v1.5`, `qwen2.5:1.5b`) se ainda não existirem em `ollama-models/`, e informa a URL ao `ai-engine`.
     - **Desativado:** o Electron encerra o processo `ollama serve` imediatamente (liberando RAM/VRAM) e o `ai-engine` passa a operar apenas com provedor remoto (ex.: OpenRouter) ou modo offline sem inferência local.

### 5.4. `frontend` (Angular 20)
- **Remoção total do Login e troca da Home pública pela Home logada:**
  - Hoje `frontend/src/app/app.ts` exibe a landing page pública (`@else` com `/auth/register` e `/auth/login`) quando `state.user()` está vazio, e só mostra `<main class="app-shell">` (com `DashboardPageComponent` na rota `''`) após login.
  - Na migração para desktop (sem versão Web e sem flag/identificador de modo):
    - **Apagar toda a implementação de login/logout:** remover o bloco `@if (state.user(); as currentUser) ... @else { ... }` de `app.ts`, remover `/auth/login`, `/auth/register`, `logout()`, o botão "Sair da conta" do menu do usuário e o card `Conta` (`Sessão protegida`) em `dashboard-page.component.ts`.
    - **Home logada direta:** o app abre diretamente dentro do `<main class="app-shell">` na rota `''` (`DashboardPageComponent` / "Visão geral") com acesso imediato a Universos, Manuscritos, Planejamento e Workspaces, sem passar por nenhuma tela de login ou landing page.
- **Comunicação direta com o `bff`:**
  - Como o próprio `bff` serve o Angular buildado em `http://127.0.0.1:<BFF_PORT>/`, todas as chamadas `/api/...` e SSE funcionam na mesma origem sem precisar de `ElectronBridgeService` para reescrever URLs ou injetar tokens desktop, mantendo `window.bearLore` (via `preload.cjs`) apenas para recursos nativos do Electron (janela, diálogos de arquivo e toggle do Ollama).

---

## 6. Política de Portas e Fluxo de Inicialização (Boot Sequence)

### 6.1. Faixa de Portas Dedicada (Sem Conflito com Programas Convencionais)
Para evitar colisões com instalações locais de PostgreSQL (`5432`), Ollama (`11434`), proxies/APIs (`8000`, `8080`, `8082`, `8083`), Angular (`4200`) ou Redis (`6379`), todos os serviços do modo desktop sobem exclusivamente em `127.0.0.1` na **faixa dedicada `54640–54649`** (seguindo a convenção da referência `54637–54639`), com **fallback automático para porta dinâmica (`127.0.0.1:0`)** caso alguma esteja ocupada:

| Serviço | Porta Convencional (Evitada) | Porta Preferida Desktop | Fallback |
|---|---|---|---|
| `postgres` | `5432` | `54640` | Dinâmica (`127.0.0.1:0`) |
| `core-api` | `8082` | `54641` | Dinâmica (`127.0.0.1:0`) |
| `bff` | `8083` / `80` | `54642` | Dinâmica (`127.0.0.1:0`) |
| `ai-engine` | `8000` | `54643` | Dinâmica (`127.0.0.1:0`) |
| `ollama` (quando ativado) | `11434` | `54644` | Dinâmica (`127.0.0.1:0`) |

> O `electron/ports.cjs` testa cada porta preferida antes do `spawn`; se já estiver em uso, aloca uma porta efêmera livre e a repassa via variável de ambiente/flag, enquanto os processos publicam a URL efetiva na linha `READY` do `stdout`.

### 6.2. Sequência de Boot

```mermaid
sequenceDiagram
    participant E as Electron (main.cjs)
    participant PG as Postgres 16 + pgvector
    participant C as core-api (Go)
    participant AI as ai-engine (Python)
    participant B as bff (Go)
    participant UI as BrowserWindow (Angular)

    E->>E: Aloca portas livres (PG, Core, AI, BFF)
    E->>PG: initdb (se 1a vez) + pg_ctl start (127.0.0.1:PG_PORT)
    PG-->>E: pg_isready OK
    E->>PG: psql: cria role, db e CREATE EXTENSION vector
    par Serviços de Backend
        E->>C: spawn core-api (CORE_API_DATABASE_URL, storage=local, auto_migrate=true)
        C-->>E: stdout: BEAR_LORE_CORE_READY
        E->>AI: spawn ai-engine (mode=desktop, ollama_url, callback=core-api)
        AI-->>E: stdout: BEAR_LORE_AI_READY
    end
    E->>B: spawn bff (CORE_API_URL, AI_ENGINE_URL, frontend_dist)
    B-->>E: stdout: BEAR_LORE_BFF_READY
    E->>UI: win.loadURL("http://127.0.0.1:<BFF_PORT>/")
```

### Ordem de Startup e Health Checks
1. **Splash / Loading instantâneo:** Abrir a `BrowserWindow` imediatamente com uma tela de carregamento leve (ou splash HTML inline) exibindo o progresso (`Iniciando banco de dados...`, `Aplicando migrations...`, `Iniciando motor de IA...`) para o usuário não achar que o app travou durante os 2–4 segundos de boot do Postgres + migrations.
2. **Watchdog de processos:** Se qualquer processo filho (`postgres`, `core-api`, `bff`, `ai-engine`) cair inesperadamente, o `main.cjs` registra o stderr em `<userData>/logs/` e notifica a UI via IPC.
3. **Instância única (`app.requestSingleInstanceLock()`):** Impedir que o usuário abra duas janelas do Electron tentando usar o mesmo `PGDATA` simultaneamente.

---

## 7. Armazenamento Local no Sistema do Usuário

Tudo que pertence ao usuário fica fora da pasta de instalação (que em `Program Files` no Windows é somente-leitura) e dentro de `app.getPath('userData')`:

```text
%APPDATA%/Bear Lore/              (Windows)
~/.config/Bear Lore/              (Linux)
├── pgdata/                       # Cluster PostgreSQL 16 + pgvector
├── artifacts/                    # Arquivos/manuscritos/anexos (substitui SeaweedFS)
├── ollama-models/                # Modelos do Ollama embutido (baixados sob demanda quando ativado)
├── config/
│   ├── settings.json             # Preferências locais (ex.: ollamaEnabled)
│   └── runtime-secrets.json      # Chaves locais criptografadas via electron.safeStorage
└── logs/
    ├── electron.log
    ├── postgres.log
    ├── ollama.log
    ├── core-api.log
    ├── bff.log
    └── ai-engine.log
```

---

## 8. Empacotamento Final (`electron-builder`) e Tamanho Estimado

Configurar `desktop/electron-builder.yml` usando `extraResources` para copiar `resources/bin/${os}-${arch}`, `resources/postgres/${os}-${arch}` e os serviços locais empacotados para `process.resourcesPath` no app empacotado:

| Componente | Tamanho Estimado (Win64) |
|---|---|
| Electron + Chromium + Angular `dist` | ~110 MB |
| PostgreSQL 16 portável enxuto + `pgvector` | ~75 MB |
| `core-api.exe` + `bff.exe` (Go) | ~35 MB |
| `ai-engine` (Python empacotado) | ~90–140 MB |
| LanguageTool 6.6 + runtime Java 17 | ~300 MB compactados antes do instalador |
| `ollama` embutido (binário + libs de aceleração) | ~150–500+ MB *(depende do pacote GPU/CUDA incluído)* |
| **Total do instalador compactado (NSIS)** | **~350–700+ MB** |

*(Obs.: Os **pesos dos modelos** do Ollama não entram no instalador; são baixados sob demanda para `<userData>/ollama-models/` apenas quando o usuário mantém o Ollama embutido ativado).*

---

## 9. Armadilhas Comuns no Windows (Checklist Preventivo)

1. **Bloqueio `EPERM` em `.exe` durante rebuild (`npm run build:all`):**
   - Já documentado em `F:\_projeto\bear-lore\bear-lore-interface\AGENTS.md`: se o Electron ou um processo órfão ainda estiver rodando, o Windows trava a sobrescrita de `core-api.exe`, `bff.exe` ou `postgres.exe`. O script de build deve verificar/avisar se há processo preso.
2. **Processos órfãos ao fechar via Gerenciador de Tarefas ou crash do Electron:**
   - No Windows, `child.kill()` no processo pai nem sempre mata subprocessos. Para `postgres.exe`, usar `pg_ctl stop -m fast`; para processos Go/Python, passar um pipe/stdin monitorado (quando `stdin` fecha com EOF no processo filho, ele faz graceful shutdown sozinho) ou usar `Job Objects` no Windows.
3. **Antivírus / Windows Defender:**
   - Binários Go/PyInstaller não assinados rodando em `%LOCALAPPDATA%` podem disparar falso positivo ou lentidão na primeira abertura. Recomenda-se assinatura de código (Code Signing) na etapa de release.
4. **Caminhos com espaços/acentos no `PGDATA`:**
   - Sempre passar argumentos como array em `spawn(exe, args, { shell: false })` e nunca concatenar comandos em string de shell.

---

## 10. Roadmap Sugerido de Execução (Por Fases)

1. **Fase 1 — Fundação `desktop/` + Postgres Portável:**
   - Criar `desktop/` com `electron/postgres.cjs` e `scripts/sync-postgres.cjs`.
   - Validar em dev: Electron sobe Postgres 16 + `pgvector`, cria role/DB, ativa extensão `vector` e para limpo no `before-quit`.
2. **Fase 2 — Remoção de Login/Web no `core-api`, `bff` e `frontend`:**
   - Adaptar `core-api` (storage em disco local, remoção de Keycloak/JWKS, migrations embarcadas, porta dinâmica + `READY`).
   - Adaptar `bff` (apagar toda implementação de login/OIDC/Redis, servir `frontend` estático, porta dinâmica + `READY`).
   - Apagar landing page e código de login/logout no `frontend`, abrindo direto na home logada (`app-shell` + `DashboardPageComponent`), e validar Electron → Postgres → `core-api` → `bff` → Angular na `BrowserWindow`.
3. **Fase 3 — Unificação do `ai-engine` + Ollama Embutido com Toggle:**
   - Remover Celery/Redis usando execução in-process para as tasks de `worker.py` e auth local no `_worker_token()`.
   - Integrar `litellm` no processo Python, empacotar o binário do `ollama` em `resources/ollama/{platform}-{arch}` com `OLLAMA_MODELS` isolado e expor o toggle de ativar/desativar na UI via IPC.
4. **Fase 4 — Remoção do `compose.yaml` e Instalador (`electron-builder`):**
   - Remover `compose.yaml` e `infrastructure/` após validar todas as rotinas locais.
   - Configurar `scripts/build-all.cjs` + `electron-builder.yml` para gerar o instalador Windows/Linux e testar em máquina limpa sem Docker, Go ou Python instalados.
