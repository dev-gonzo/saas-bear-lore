# Artifact Management — UC-019

O registro técnico usa prefixo `tenants/{tenantId}/artifacts/{artifactId}/v{version}`, mas o prefixo não autoriza acesso: a autorização central e RLS são obrigatórias. Objetos entram em `quarantine`; só migram para `artifacts` após scanner e extrator aprovados. O checksum SHA-256 e tamanho máximo de 25 MiB são registrados antes de disponibilizar.

O AI Engine não recebe credencial de S3. URLs assinadas e operações reais de upload/download serão expostas somente em casos de uso posteriores, sempre curtas e autorizadas.
