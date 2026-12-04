# Nginx local — UC-015

O Nginx é a única origem pública local: `http://localhost:8080` para a SPA/BFF e `http://localhost:8081` para a identidade. Banco, Redis, storage, Core API, AI Engine e Worker permanecem sem portas publicadas.

O ambiente local usa HTTP como exceção explicitamente limitada ao Compose de desenvolvimento. Cookies de sessão são `Secure` fora do modo local; TLS local é requisito antes de qualquer ambiente compartilhado. Nginx aplica fallback da SPA, limite de upload de 25 MiB e desativa buffering no caminho `/api/` para preservar SSE.
