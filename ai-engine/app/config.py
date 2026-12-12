from functools import lru_cache

from pydantic import Field
from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_file=".env", extra="ignore")
    service_name: str = "ai-engine"
    environment: str = "local"
    ai_engine_mode: str = "mock"
    redis_url: str = Field(default="redis://:change-me-local-only@redis:6379/0")
    litellm_url: str = "http://litellm:4000"
    litellm_master_key: str = ""
    litellm_model: str = "bear-lore-mock"
    litellm_timeout_seconds: float = 3.0
    litellm_context_timeout_seconds: float = 600.0
    litellm_max_retries: int = 1
    contextualization_model: str = Field(default="openrouter-context", validation_alias="AI_ENGINE_CONTEXT_MODEL")
    openrouter_embedding_gateway_model: str = Field(default="openrouter-embeddings", validation_alias="AI_ENGINE_OPENROUTER_EMBEDDING_MODEL")
    openrouter_embedding_model: str = Field(default="openrouter/nvidia/nemotron-3.5-embed-8b:free", validation_alias="OPENROUTER_EMBEDDING_MODEL")
    embedding_provider: str = Field(default="local", validation_alias="AI_ENGINE_EMBEDDING_PROVIDER")
    openrouter_min_request_interval_seconds: float = Field(default=3.2, gt=0, validation_alias="OPENROUTER_MIN_REQUEST_INTERVAL_SECONDS")
    ollama_enabled: bool = True
    ollama_url: str = Field(default="http://127.0.0.1:11434", validation_alias="AI_ENGINE_OLLAMA_URL")
    context_model_local: str = "qwen3:4b-instruct-2507-q4_K_M"
    chat_model_local: str = "qwen2.5:1.5b"
    embedding_model: str = Field(default="nomic-embed-text:v1.5", validation_alias="AI_ENGINE_EMBEDDING_MODEL")
    embedding_timeout_seconds: float = Field(default=60.0, validation_alias="AI_ENGINE_EMBEDDING_TIMEOUT_SECONDS")
    process_modes: dict[str, str] = Field(
        default_factory=lambda: {
            "contextualization": "local",
            "chat": "local",
            "embeddings": "local",
            "review": "local",
        }
    )
    process_models: dict[str, str] = Field(default_factory=dict)
    external_models: dict[str, dict[str, str]] = Field(default_factory=dict)
    external_provider: str = "openrouter"
    external_base_url: str = "https://openrouter.ai/api/v1"
    external_model: str = "meta/muse-ember-1.1:free"
    external_embedding_model: str = "openai/text-embedding-3-small"
    external_api_key: str = ""
    worker_core_client_id: str = "bear-lore-worker-internal"
    worker_core_client_secret: str = ""
    worker_core_callback_url: str = "http://core-api:8082"
    contextualization_system_key: str = Field(default="", validation_alias="CONTEXTUALIZATION_SYSTEM_KEY")


@lru_cache
def get_settings() -> Settings:
    return Settings()
