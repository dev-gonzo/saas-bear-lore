# Fundação multi-tenant — UC-018

`tenant_id` é sempre estabelecido dentro de uma transação pelo Core API com `set_config(..., true)`. As tabelas técnicas têm chave composta com tenant, RLS forçado e política com falha fechada: sem `app.tenant_id`, a leitura/escrita não encontra uma política válida.

O runtime usa apenas o papel `bear_lore_runtime`; migrations são aplicadas por credencial administrativa separada. Nenhum cache privado pode ser compartilhado entre tenants e logs carregam somente correlação, nunca conteúdo ou identificadores de tenant.
