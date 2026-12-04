# ADR-0006 — Segurança local, isolamento e quarentena

**Status:** Aceito  
**Data:** 2026-12-03

## Decisão

Nginx é a única borda local. O BFF mantém sessões opacas no Redis, usa Authorization Code com PKCE e não entrega tokens à SPA. A comunicação BFF–Core usa client credentials do Keycloak; o Core valida assinatura e `azp` antes de aceitar contexto técnico.

Contexto de tenant é aplicado com `SET LOCAL` em transação, RLS forçado e políticas com falha fechada. Artefatos iniciam em quarentena. ClamAV recebe uma rede de saída exclusiva para atualizar assinaturas, mas não publica porta; Tika e ClamAV seguem internos.

## Consequências

HTTP em localhost continua exceção de desenvolvimento. Em ambiente compartilhado, cookies `Secure`, TLS e resolução DNS controlada são obrigatórios. O volume do SeaweedFS local pode ser recriado para trocar credenciais; nunca é procedimento para ambiente com dados reais.
