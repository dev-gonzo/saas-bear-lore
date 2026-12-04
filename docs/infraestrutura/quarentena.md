# Quarentena e extração — UC-020

ClamAV e Apache Tika são opcionais no perfil Compose `document-security`, ambos internos. ClamAV (GPL-2.0) e Tika (Apache-2.0) foram avaliados para desenvolvimento; antes de produção, revisão operacional e de licenças é obrigatória.

Uma falha do scanner, timeout, arquivo acima de 25 MiB ou indisponibilidade do extrator mantém o objeto em quarentena. Nenhuma rota disponibiliza objeto sem estado `available`.
