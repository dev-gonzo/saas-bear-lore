# BFF

Bootstrap do Backend for Frontend. Os destinos futuros são configurados por `BFF_CORE_API_URL`, `BFF_AI_ENGINE_URL` e `BFF_OIDC_ISSUER_URL`; este estágio não faz chamadas a eles.

`/health/live` e `/health/ready` são independentes de Core API e Keycloak. Clientes HTTP aplicam timeout configurável; o helper SSE define apenas os cabeçalhos do protocolo.
