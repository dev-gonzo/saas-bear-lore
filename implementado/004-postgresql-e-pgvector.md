# UC-004 — PostgreSQL e pgvector

**Dependências:** UC-003

**Estado:** Implementado. Evidências: `docs/evidencias/UC-004.md`.

## Objetivo e escopo
Configurar imagem compatível, volume, health, extensão vector no banco da aplicação, bancos lógicos app/keycloak e gateway se necessário, credenciais e papéis separados, ferramenta de migrations a validar.

## Critérios de aceite
Conexões com papéis próprios; extensão disponível; dados persistem após restart; papel runtime sem privilégios administrativos.

## Fora do escopo
Funcionalidades de negócio, dados reais, contratação de infraestrutura, testes unitários e integrações externas pagas não autorizadas.
