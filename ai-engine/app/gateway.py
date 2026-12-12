import json
import logging
import os
import re
import time
from dataclasses import dataclass
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen

from app.config import Settings
from app.openrouter_limiter import OpenRouterThrottleUnavailable, wait_for_openrouter_slot

logger = logging.getLogger(__name__)


class GatewayError(Exception):
    """A safe, content-free gateway failure."""


@dataclass(frozen=True)
class Completion:
    output: str
    model: str
    latency_ms: int
    retries: int
    finish_reason: str = ""
    prompt_tokens: int = 0
    completion_tokens: int = 0


class LiteLLMClient:
    def __init__(self, settings: Settings):
        self._settings = settings

    def complete_mock(self, prompt: str) -> Completion:
        return self.complete_messages([{"role": "user", "content": prompt}], temperature=0)

    def _resolve_target(self, chosen_model: str) -> tuple[str, str, str, str]:
        litellm_url = self._settings.litellm_url.strip().rstrip("/")
        if litellm_url and "://litellm:" not in litellm_url:
            return f"{litellm_url}/v1/chat/completions", self._settings.litellm_master_key, chosen_model, "openai-compatible"

        if chosen_model == "review":
            process_key = "review"
        elif chosen_model in {"local-context", self._settings.contextualization_model}:
            process_key = "contextualization"
        else:
            process_key = "chat"
        mode = self._settings.process_modes.get(process_key, "local")
        if mode == "disabled":
            raise GatewayError(f"IA desativada para {process_key}")

        selection = self._settings.process_models.get(process_key, "")
        configured_model = None
        if mode == "external" and selection.startswith("external:"):
            configured_model = self._settings.external_models.get(selection.removeprefix("external:"))
            if not configured_model:
                raise GatewayError("Modelo externo selecionado não está configurado")

        if configured_model:
            provider = configured_model.get("provider", "").strip().lower()
            resolved_model = configured_model.get("model", "").strip()
            base = configured_model.get("baseUrl", "").strip().rstrip("/")
            api_key = configured_model.get("apiKey", "").strip()
        else:
            provider = self._settings.external_provider.strip().lower()
            resolved_model = (self._settings.external_model or os.getenv("OPENROUTER_CHAT_MODEL", "meta/muse-ember-1.1:free")).removeprefix("openrouter/")
            base = (self._settings.external_base_url or os.getenv("OPENROUTER_API_BASE", "https://openrouter.ai/api/v1")).strip().rstrip("/")
            api_key = self._settings.external_api_key.strip() or os.getenv("OPENROUTER_API_KEY", "").strip()
            if mode == "local" and selection.startswith("local:"):
                resolved_model = selection.removeprefix("local:").strip()

        if (mode == "external" or self._settings.ai_engine_mode == "live") and api_key:
            if provider not in {"anthropic", "gemini", "openai", "openrouter", "openai-compatible"}:
                raise GatewayError("Provedor externo inválido")
            if not resolved_model or not base:
                raise GatewayError("Modelo ou URL base externa não configurada")
            if provider == "anthropic":
                endpoint = f"{base}/v1/messages" if not base.endswith("/v1") else f"{base}/messages"
            elif provider == "gemini":
                endpoint = f"{base}/models/{resolved_model}:generateContent"
            else:
                endpoint = f"{base}/chat/completions"
            return endpoint, api_key, resolved_model, provider

        if mode == "external":
            raise GatewayError("Chave de API externa não configurada")

        if not self._settings.ollama_enabled:
            raise GatewayError("IA local (Ollama) desativada nas configurações")

        # Local Ollama OpenAI-compatible endpoint
        ollama_base = self._settings.ollama_url.strip().rstrip("/") or "http://127.0.0.1:11434"
        local_model_map = {
            "local-small": self._settings.chat_model_local or os.getenv("OLLAMA_SMALL_MODEL", "qwen2.5:1.5b"),
            "local-context": self._settings.context_model_local or os.getenv("OLLAMA_CONTEXT_MODEL", "qwen3:4b-instruct-2507-q4_K_M"),
            "review": (selection.removeprefix("local:").strip() if mode == "local" and selection.startswith("local:") else self._settings.context_model_local or os.getenv("OLLAMA_CONTEXT_MODEL", "qwen3:4b-instruct-2507-q4_K_M")),
            "bear-lore-mock": self._settings.chat_model_local or os.getenv("OLLAMA_SMALL_MODEL", "qwen2.5:1.5b"),
        }
        resolved_model = local_model_map.get(chosen_model, chosen_model)
        return f"{ollama_base}/v1/chat/completions", "ollama", resolved_model, "openai-compatible"

    @staticmethod
    def _provider_request(provider: str, target_model: str, messages: list[dict[str, str]], temperature: float, json_mode: bool, max_tokens: int | None = None) -> tuple[dict, dict[str, str]]:
        if provider == "anthropic":
            system = "\n\n".join(message["content"] for message in messages if message.get("role") == "system")
            conversation = [
                {"role": "assistant" if message.get("role") == "assistant" else "user", "content": message.get("content", "")}
                for message in messages if message.get("role") != "system"
            ]
            body = {"model": target_model, "max_tokens": max_tokens or 4096, "messages": conversation, "temperature": temperature}
            if system:
                body["system"] = system
            return body, {"anthropic-version": "2023-06-01"}
        if provider == "gemini":
            system = "\n\n".join(message["content"] for message in messages if message.get("role") == "system")
            contents = [
                {"role": "model" if message.get("role") == "assistant" else "user", "parts": [{"text": message.get("content", "")}]}
                for message in messages if message.get("role") != "system"
            ]
            body = {"contents": contents, "generationConfig": {"temperature": temperature}}
            if max_tokens is not None:
                body["generationConfig"]["maxOutputTokens"] = max_tokens
            if system:
                body["systemInstruction"] = {"parts": [{"text": system}]}
            if json_mode:
                body["generationConfig"]["responseMimeType"] = "application/json"
            return body, {}
        body = {"model": target_model, "messages": messages, "temperature": temperature}
        if max_tokens is not None:
            body["max_tokens"] = max_tokens
        # OpenRouter's JSON-mode support varies by model/provider. Keep JSON
        # constrained by the prompt there and parse the returned object; some
        # routed models respond with a null message when response_format is set.
        if json_mode and provider != "openrouter":
            body["response_format"] = {"type": "json_object"}
        return body, {}

    @staticmethod
    def _extract_output(provider: str, body: dict) -> str:
        if provider == "anthropic":
            return "".join(item.get("text", "") for item in body["content"] if item.get("type") == "text")
        if provider == "gemini":
            return "".join(part.get("text", "") for part in body["candidates"][0]["content"]["parts"])
        content = body["choices"][0]["message"]["content"]
        if content is None:
            raise GatewayError("provider returned empty message content")
        if isinstance(content, list):
            return "".join(item.get("text", "") for item in content if isinstance(item, dict))
        return str(content)

    @staticmethod
    def _response_metrics(provider: str, body: dict) -> tuple[str, int, int]:
        if provider == "anthropic":
            usage = body.get("usage", {})
            return str(body.get("stop_reason") or ""), int(usage.get("input_tokens") or 0), int(usage.get("output_tokens") or 0)
        if provider == "gemini":
            candidate = (body.get("candidates") or [{}])[0]
            usage = body.get("usageMetadata", {})
            return str(candidate.get("finishReason") or ""), int(usage.get("promptTokenCount") or 0), int(usage.get("candidatesTokenCount") or 0)
        choice = (body.get("choices") or [{}])[0]
        usage = body.get("usage", {})
        return str(choice.get("finish_reason") or ""), int(usage.get("prompt_tokens") or 0), int(usage.get("completion_tokens") or 0)

    def complete_messages(
        self,
        messages: list[dict[str, str]],
        temperature: float = 0.2,
        model: str | None = None,
        timeout_seconds: float | None = None,
        max_retries: int | None = None,
        json_mode: bool = False,
        max_tokens: int | None = None,
    ) -> Completion:
        chosen_model = (model or self._settings.litellm_model).strip()
        endpoint_url, api_key, target_model, provider = self._resolve_target(chosen_model)
        timeout = timeout_seconds if timeout_seconds is not None else self._settings.litellm_timeout_seconds
        retries = max_retries if max_retries is not None else self._settings.litellm_max_retries
        request_payload, provider_headers = self._provider_request(provider, target_model, messages, temperature, json_mode, max_tokens)
        payload = json.dumps(request_payload).encode()
        last_error: Exception | None = None
        for attempt in range(retries + 1):
            started = time.monotonic()
            headers = {"Content-Type": "application/json"}
            if api_key:
                if provider == "anthropic":
                    headers["x-api-key"] = api_key
                elif provider == "gemini":
                    headers["x-goog-api-key"] = api_key
                else:
                    headers["Authorization"] = f"Bearer {api_key}"
            headers.update(provider_headers)
            request = Request(
                endpoint_url,
                data=payload,
                method="POST",
                headers=headers,
            )
            try:
                if self._settings.ai_engine_mode == "live":
                    wait_for_openrouter_slot(self._settings)
                # Background contextualization passes 0 to request the longer context
                # timeout while still bounding calls so a stalled model cannot freeze
                # the single-concurrency worker indefinitely.
                effective_timeout = self._settings.litellm_context_timeout_seconds if timeout <= 0 else timeout
                with urlopen(request, timeout=effective_timeout) as response:
                    body = json.loads(response.read())
                output = self._extract_output(provider, body)
                finish_reason, prompt_tokens, completion_tokens = self._response_metrics(provider, body)
                output = re.sub(r"<think>[\s\S]*?</think>", "", output).strip()
                return Completion(output=output, model=target_model, latency_ms=int((time.monotonic() - started) * 1000), retries=attempt, finish_reason=finish_reason, prompt_tokens=prompt_tokens, completion_tokens=completion_tokens)
            except (HTTPError, URLError, TimeoutError, OSError, KeyError, IndexError, TypeError, ValueError, json.JSONDecodeError, OpenRouterThrottleUnavailable) as error:
                logger.warning("LLM gateway call failed for url=%s model=%s attempt=%s: %s", endpoint_url, target_model, attempt + 1, type(error).__name__)
                last_error = error
        raise GatewayError("gateway unavailable") from last_error
