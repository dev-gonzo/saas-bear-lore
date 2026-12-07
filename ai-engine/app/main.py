from datetime import UTC, datetime

from fastapi import FastAPI, Header, HTTPException

from app.config import get_settings
from app.gateway import GatewayError, LiteLLMClient
from app.schemas import ArtifactScanJobRequest, AuthorizedMockRequest, HealthStatus, ManuscriptReviewJobRequest, MockCompletionRequest, MockCompletionResponse
from app.worker import artifact_scan, manuscript_review

settings = get_settings()
app = FastAPI(title="Bear Lore AI Engine", version="0.1.0", docs_url=None, redoc_url=None)
gateway = LiteLLMClient(settings)


@app.get("/health/live", response_model=HealthStatus)
def live() -> HealthStatus:
    return HealthStatus(status="ok", service=settings.service_name, timestamp=datetime.now(UTC))


@app.get("/health/ready", response_model=HealthStatus)
def ready() -> HealthStatus:
    return HealthStatus(status="ok", service=settings.service_name, timestamp=datetime.now(UTC), checks={"mode": settings.ai_engine_mode})


@app.post("/internal/technical/mock-completion", response_model=MockCompletionResponse)
def mock_completion(request: MockCompletionRequest) -> MockCompletionResponse:
    if settings.ai_engine_mode != "mock":
        raise HTTPException(status_code=503, detail="live mode is disabled")
    try:
        result = gateway.complete_mock(request.prompt)
    except GatewayError as error:
        raise HTTPException(status_code=503, detail="gateway unavailable") from error
    return MockCompletionResponse(output=result.output, model=result.model, latency_ms=result.latency_ms, retries=result.retries)


@app.post("/internal/technical/authorized-mock", response_model=MockCompletionResponse)
def authorized_mock(request: AuthorizedMockRequest, x_bear_lore_tenant_id: str = Header(default=""), x_bear_lore_subject: str = Header(default="")) -> MockCompletionResponse:
    if request.tenant_id != x_bear_lore_tenant_id or request.subject != x_bear_lore_subject:
        raise HTTPException(status_code=403, detail="context rejected")
    return mock_completion(MockCompletionRequest(prompt=request.prompt))


@app.post("/internal/jobs/artifact-scan", status_code=202)
def enqueue_artifact_scan(request: ArtifactScanJobRequest) -> dict[str, str]:
    task = artifact_scan.delay(
        artifact_id=request.artifact_id,
        tenant_id=request.tenant_id,
        version=request.version,
        idempotency_key=request.idempotency_key,
        download_path=request.download_path,
    )
    return {"status": "queued", "taskId": str(task.id)}


@app.post("/internal/jobs/manuscript-review", status_code=202)
def enqueue_manuscript_review(request: ManuscriptReviewJobRequest) -> dict[str, str]:
    task = manuscript_review.delay(
        job_id=request.job_id,
        work_id=request.work_id,
        workspace_id=request.workspace_id,
        subject=request.subject,
        language=request.language,
    )
    return {"status": "queued", "taskId": str(task.id)}
