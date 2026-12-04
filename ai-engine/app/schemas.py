from datetime import datetime

from pydantic import BaseModel, ConfigDict, Field


class HealthStatus(BaseModel):
    model_config = ConfigDict(extra="forbid")
    status: str = Field(pattern="^(ok|degraded|unavailable)$")
    service: str = Field(pattern="^[a-z][a-z0-9-]{1,62}$")
    timestamp: datetime
    checks: dict[str, str] | None = None


class MockCompletionRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    prompt: str = Field(min_length=1, max_length=512)


class MockCompletionResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")
    output: str
    model: str
    latency_ms: int = Field(ge=0)
    retries: int = Field(ge=0)
