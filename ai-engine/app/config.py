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
    litellm_max_retries: int = 1
    worker_core_client_id: str = "bear-lore-worker-internal"
    worker_core_client_secret: str = ""
    worker_core_callback_url: str = "http://core-api:8082"


@lru_cache
def get_settings() -> Settings:
    return Settings()
