# Esteira CI/CD e matriz de ambientes

O workflow `foundation-ci` valida contratos JSON, compila Core API e BFF, verifica sintaxe do AI Engine e gera o build Angular. Não executa testes unitários, chamadas de IA, migrações destrutivas nem deploy.

| Aspecto | Local | Produção planejada |
|---|---|---|
| Infraestrutura | Docker Compose | App Platform, Droplets e VPC aprovados |
| Banco | PostgreSQL local | Managed PostgreSQL |
| Objetos | SeaweedFS | Spaces privado |
| Segredos | `.env` ignorado | secrets do provedor, nunca Git |
| Publicação | não aplicável | aprovação manual posterior |

Rollback planejado: interromper o rollout, restaurar a imagem imutável anterior e executar restauração validada de banco/objetos quando necessário. Terraform e qualquer `apply` permanecem fora deste caso.
