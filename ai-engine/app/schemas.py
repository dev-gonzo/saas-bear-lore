from datetime import datetime
from typing import Any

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


class AuthorizedMockRequest(MockCompletionRequest):
    tenant_id: str = Field(pattern=r"^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
    subject: str = Field(min_length=1, max_length=128)


class ArtifactScanJobRequest(BaseModel):
    model_config = ConfigDict(extra="forbid", populate_by_name=True)
    artifact_id: str = Field(alias="artifactId", min_length=1)
    tenant_id: str = Field(alias="tenantId", pattern=r"^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
    version: int = Field(ge=1)
    idempotency_key: str = Field(alias="idempotencyKey", min_length=1)
    download_path: str = Field(alias="downloadPath", min_length=1)


class ManuscriptReviewJobRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    job_id: str = Field(min_length=1)
    work_id: str = Field(min_length=1)
    workspace_id: str = Field(min_length=1)
    subject: str = Field(min_length=1)
    language: str = Field(default="pt-BR", min_length=2, max_length=20)


class StyleReviewRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    text: str = Field(min_length=1, max_length=60000)
    language: str = Field(default="pt-BR", min_length=2, max_length=20)


class ChapterContextualizeRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    section_id: str = Field(min_length=1)
    chapter_title: str = Field(default="Capítulo", max_length=240)
    work_title: str = Field(default="", max_length=240)
    work_authors: list[str] = Field(default_factory=list)
    text: str = Field(min_length=1, max_length=300000)


class ContextualizeJobRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    job_id: str = Field(min_length=1)


class ChatContextBlock(BaseModel):
    model_config = ConfigDict(extra="forbid")
    sectionId: str
    chapterTitle: str = ""
    chunkType: str = "PARAGRAPH"
    chunkIndex: int = 0
    content: str
    source: str = "primary"
    score: float = 1.0


class ManuscriptChatRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    question: str = Field(min_length=1, max_length=2000)
    history: list[dict[str, str]] = Field(default_factory=list)
    context_blocks: list[ChatContextBlock] = Field(default_factory=list)
    work_metadata: dict[str, Any] = Field(default_factory=dict)


class EmbeddingRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    texts: list[str] = Field(min_length=1, max_length=64)
    input_type: str = Field(default="document", pattern="^(document|query)$")
