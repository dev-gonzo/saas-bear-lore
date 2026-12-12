# ADR-0024 — Configuração desktop de provedores de IA

- Status: Aceita
- Data: 2026-12-09

## Contexto

O aplicativo desktop precisa permitir configurar provedores externos de texto sem depender de um serviço gateway legado. Alterações devem persistir no momento da ação correspondente, sem um botão global de salvar.

## Decisão

- Configurações de processo, modelos locais, provedores e modelos remotos são persistidos automaticamente quando alterados ou adicionados. A ativação do Ollama e operações de download/remoção de modelos também continuam imediatas.
- Cada provedor externo tem uma credencial criptografada compartilhada por todos os seus modelos. O catálogo da interface agrupa modelos dentro do provedor.
- Provedores externos suportados: Anthropic Messages, Google Gemini `generateContent`, OpenAI Chat Completions, OpenRouter e qualquer endpoint compatível com a API OpenAI.
- Chaves permanecem no armazenamento seguro do Electron e nunca são devolvidas à interface.
- Embeddings externos usam um modelo separado configurável por provedor; Anthropic fica indisponível para esse fluxo por não oferecer embeddings.
- O status do Ollama é mostrado somente em Configurações, não na navegação lateral.

## Consequências

- A seleção de provedor determina o protocolo de geração e embeddings no AI Engine.
- As URLs padrão são preenchidas para provedores nativos; URL base editável fica disponível para o modo genérico.
- Provedores e modelos escolhidos podem ter custos e políticas próprias; nenhuma inferência externa é executada durante a validação desta alteração.
