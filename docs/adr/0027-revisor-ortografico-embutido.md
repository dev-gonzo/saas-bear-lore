# ADR-0027 — Revisor ortográfico local embutido

- Status: Aceita
- Data: 2026-12-10

## Contexto

O Core API ainda usava o hostname `languagetool` da antiga topologia Compose. No aplicativo Electron, esse serviço não era iniciado e as solicitações de revisão retornavam `available: false`.

## Decisão

- Incluir LanguageTool standalone e um runtime Temurin Java 17 nos recursos do instalador desktop.
- O script de build baixa versões fixas, verifica o SHA-256 do LanguageTool e o checksum publicado pelo Temurin, e prepara os recursos por plataforma.
- O Electron inicia o serviço em uma porta local alocada antes do Core API, passa a URL por `LANGUAGETOOL_URL` e encerra o processo no fechamento do app.
- O servidor permanece local e não envia manuscritos a serviços externos. O revisor continua usando o contrato de revisão existente.

## Consequências

- O instalador cresce pelo pacote de revisão e pelo runtime Java; o usuário não precisa instalar Java separadamente.
- O projeto inclui os avisos/licenças de LanguageTool (LGPL) e Temurin (GPL com Classpath Exception).
- Se os recursos empacotados estiverem ausentes ou o processo não iniciar, a interface deve continuar utilizável e a revisão deve informar indisponibilidade.
