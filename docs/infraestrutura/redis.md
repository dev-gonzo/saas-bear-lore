# Redis

Redis usa `redis:7.4.2-alpine`, AOF com `appendfsync everysec`, autenticação e política `noeviction`. Não publica portas e usa somente a rede `internal`.

Os namespaces de chave serão definidos pelos consumidores (`session:`, `cache:`, `celery:`); jobs não podem ser expulsos por cache. Se políticas futuras forem incompatíveis, instâncias separadas serão avaliadas.
