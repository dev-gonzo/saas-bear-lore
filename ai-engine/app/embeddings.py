from __future__ import annotations

import json
import math
from typing import Any
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen

from app.config import Settings
from app.openrouter_limiter import OpenRouterThrottleUnavailable, wait_for_openrouter_slot


class EmbeddingError(RuntimeError):
    """Safe embedding failure without manuscript content."""


def embed_texts(texts: list[str], settings: Settings, input_type: str) -> tuple[list[list[float]], str]:
    emb_mode = settings.process_modes.get("embeddings", "local")
    if emb_mode == "disabled":
        raise EmbeddingError("Embeddings desativados nas configurações")
    prefix = "search_query: " if input_type == "query" else "search_document: "
    use_configured_external = emb_mode == "external"
    use_openrouter = not use_configured_external and settings.ai_engine_mode == "live" and settings.embedding_provider == "openrouter"
    if not use_configured_external and not use_openrouter and not settings.ollama_enabled:
        raise EmbeddingError("IA local (Ollama) desativada nas configurações")
    selection = settings.process_models.get("embeddings", "")
    configured_model = None
    if use_configured_external and selection.startswith("external:"):
        configured_model = settings.external_models.get(selection.removeprefix("external:"))
        if not configured_model:
            raise EmbeddingError("Modelo externo selecionado não está configurado")
    external_provider = (configured_model or {}).get("provider", settings.external_provider).strip().lower()
    if use_configured_external and external_provider == "anthropic":
        raise EmbeddingError("Anthropic não oferece embeddings; selecione IA Local para esse processo")
    model_name = (configured_model or {}).get("model", settings.external_embedding_model) if use_configured_external else (
        settings.openrouter_embedding_model.removeprefix("openrouter/") if use_openrouter else settings.embedding_model
    )
    external_api_key = (configured_model or {}).get("apiKey", settings.external_api_key).strip()
    external_base_url = (configured_model or {}).get("baseUrl", settings.external_base_url).strip().rstrip("/")
    if not texts:
        return [], model_name

    model_inputs = texts if use_configured_external or use_openrouter else [prefix + text for text in texts]
    headers = {"Content-Type": "application/json"}
    if use_configured_external:
        api_key = external_api_key
        if not api_key:
            raise EmbeddingError("Chave de API externa não configurada")
        base = external_base_url
        if external_provider == "gemini":
            endpoint = f"{base}/models/{model_name}:batchEmbedContents"
            body = {"requests": [{"model": f"models/{model_name}", "content": {"parts": [{"text": text}]}} for text in model_inputs]}
            headers["x-goog-api-key"] = api_key
        else:
            endpoint = f"{base}/embeddings"
            body = {"model": model_name, "input": model_inputs, "encoding_format": "float"}
            headers["Authorization"] = f"Bearer {api_key}"
        payload = json.dumps(body).encode()
        req = Request(endpoint, data=payload, method="POST", headers=headers)
    elif use_openrouter:
        payload = json.dumps({
            "model": settings.openrouter_embedding_gateway_model,
            "input": model_inputs,
            "encoding_format": "float",
        }).encode()
        headers["Authorization"] = f"Bearer {settings.litellm_master_key}"
        req = Request(f"{settings.litellm_url.rstrip('/')}/v1/embeddings", data=payload, method="POST", headers=headers)
    else:
        payload = json.dumps({"model": settings.embedding_model, "input": model_inputs}).encode()
        req = Request(f"{settings.ollama_url.rstrip('/')}/api/embed", data=payload, method="POST", headers=headers)
    try:
        if use_openrouter or (use_configured_external and external_provider == "openrouter"):
            wait_for_openrouter_slot(settings)
        with urlopen(req, timeout=settings.embedding_timeout_seconds) as response:
            body: dict[str, Any] = json.loads(response.read())
        if use_configured_external and external_provider == "gemini":
            vectors = [item.get("values") for item in body.get("embeddings", []) if isinstance(item, dict)]
        elif use_configured_external or use_openrouter:
            vectors = [item.get("embedding") for item in body.get("data", []) if isinstance(item, dict)]
        else:
            vectors = body.get("embeddings")
        if not isinstance(vectors, list) or len(vectors) != len(texts):
            raise EmbeddingError("embedding service returned an invalid result")
        cleaned: list[list[float]] = []
        for vector in vectors:
            if not isinstance(vector, list) or not vector or any(
                not isinstance(n, (int, float)) or not math.isfinite(n) for n in vector
            ):
                raise EmbeddingError("embedding service returned an invalid vector")
            cleaned.append([float(n) for n in vector])
        dimensions = len(cleaned[0])
        if any(len(vector) != dimensions for vector in cleaned):
            raise EmbeddingError("embedding service returned incompatible dimensions")
        full_model_name = f"{external_provider}/{model_name}" if use_configured_external else model_name
        return cleaned, full_model_name
    except (HTTPError, URLError, TimeoutError, json.JSONDecodeError, KeyError, OpenRouterThrottleUnavailable) as error:
        raise EmbeddingError("embedding service unavailable") from error
