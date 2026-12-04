# E2E Bear Lore

Instale dependências com `npm ci` e execute `npm test` no diretório `e2e/`, com o Compose `bear-lore` ativo. Localmente a origem padrão é `http://localhost:8080`; no serviço Compose, `E2E_BASE_URL=http://nginx`.

Execução completa no mesmo projeto Compose:

```powershell
docker compose --profile e2e run --rm playwright
```

Para um domínio ou UC, use o nome do arquivo ou `--grep`:

```powershell
npx playwright test tests/api/workspace-universes.spec.ts
npx playwright test --grep "UC-047"
```

O relatório HTML fica em `e2e/playwright-report/` e o JUnit em `e2e/test-results/junit.xml`. A matriz em `coverage-matrix.md` é a fonte para cenários ainda bloqueados; não os trate como cobertura aprovada.
