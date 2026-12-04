# Contratos Bear Lore

Os contratos deste diretório são a fonte versionada para comunicação técnica entre serviços. O documento inicial não define operações de negócio: expõe somente health checks e componentes reutilizáveis.

## Versionamento

- A versão semântica do contrato é `info.version` no OpenAPI e `version` nos envelopes JSON.
- Alterações incompatíveis exigem uma nova versão principal e ADR.
- Campos novos opcionais são compatíveis; remover ou alterar significado de campo é incompatível.
- Consumidores geram clientes a partir de uma versão fixada do contrato; não usar `latest`.

## Organização

- `openapi/foundation.openapi.json`: contrato OpenAPI técnico inicial.
- `schemas/`: schemas JSON reutilizáveis e independentes de runtime.
- `CONVENCOES.md`: regras normativas para HTTP, autenticação, tenant, SSE e jobs.
- `schemas/workspace-rbac.schema.json`: papéis e capacidades internas de workspace.

## Validação local

Os JSON Schemas e o OpenAPI são JSON válidos e podem ser verificados sem instalar dependências:

```powershell
Get-ChildItem contracts -Recurse -Filter *.json | ForEach-Object {
  Get-Content -Raw $_.FullName | ConvertFrom-Json | Out-Null
}
```
