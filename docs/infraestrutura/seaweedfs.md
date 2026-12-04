# SeaweedFS local

O SeaweedFS usa licença Apache-2.0 e expõe uma API compatível com S3. A imagem `chrislusf/seaweedfs:4.05` é fixada para desenvolvimento local; produção continua usando DigitalOcean Spaces.

O endpoint S3 interno é `http://seaweedfs:8333`; não há portas publicadas. O bootstrap cria o bucket privado `artifacts`; `temporary`, `quarantine` e `backups` serão criados pelo cliente administrativo do UC-006. URLs assinadas devem passar pelo Core e pelo proxy público posterior.
