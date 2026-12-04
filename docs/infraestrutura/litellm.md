# LiteLLM local

O gateway usa `ghcr.io/berriai/litellm:main-latest` por exceção temporária autorizada para desenvolvimento local. Produção não pode usar tag flutuante. O único alias é `bear-lore-mock`; provedores externos não possuem credenciais nem endpoint configurado.

Para respostas sem custo, o cliente deve enviar `mock_response` na requisição LiteLLM. O gateway exige master key proveniente somente do `.env` local.
