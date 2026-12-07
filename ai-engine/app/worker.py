import json
import os
import socket
import struct
from urllib.parse import urlencode
from urllib.request import Request, urlopen
from celery import Celery

from app.config import get_settings

settings = get_settings()
celery_app = Celery("bear_lore_worker", broker=settings.redis_url, backend=settings.redis_url)
celery_app.conf.update(task_default_queue="bear-lore.technical", task_acks_late=True, task_time_limit=30, task_soft_time_limit=25, task_track_started=True, broker_connection_retry_on_startup=True)


def _worker_token() -> str:
    token_request = Request(
        "http://keycloak:8080/realms/bear-lore/protocol/openid-connect/token",
        data=urlencode(
            {
                "grant_type": "client_credentials",
                "client_id": settings.worker_core_client_id,
                "client_secret": settings.worker_core_client_secret,
            }
        ).encode(),
        method="POST",
    )
    with urlopen(token_request, timeout=5) as response:
        return json.loads(response.read())["access_token"]


def _scan_with_clamav(data: bytes) -> str:
    host = os.getenv("CLAMAV_HOST", "clamav")
    port = int(os.getenv("CLAMAV_PORT", "3310"))
    try:
        with socket.create_connection((host, port), timeout=10) as sock:
            sock.sendall(b"zINSTREAM\x00")
            chunk_size = 8192
            for offset in range(0, len(data), chunk_size):
                chunk = data[offset : offset + chunk_size]
                sock.sendall(struct.pack(">I", len(chunk)) + chunk)
            sock.sendall(struct.pack(">I", 0))
            response = sock.recv(4096).decode("utf-8", errors="replace").strip("\x00\r\n ")
        if response.endswith("OK"):
            return "CLEAN"
        if "FOUND" in response:
            return f"INFECTED:{response}"
        return "SCANNER_UNAVAILABLE"
    except OSError:
        return "SCANNER_UNAVAILABLE"


@celery_app.task(bind=True, autoretry_for=(RuntimeError,), retry_backoff=True, retry_jitter=True, retry_kwargs={"max_retries": 2})
def technical_echo(self, idempotency_key: str, tenant_id: str = "11111111-1111-4111-8111-111111111111") -> dict[str, str]:
    """Technical, side-effect-free task used only to validate the worker pipeline."""
    if not idempotency_key:
        raise ValueError("idempotency_key is required")
    token = _worker_token()
    payload = {"tenantId": tenant_id, "idempotencyKey": idempotency_key, "taskId": self.request.id, "status": "succeeded"}
    callback = Request(settings.worker_core_callback_url.rstrip("/") + "/internal/technical/jobs/callback", data=json.dumps(payload).encode(), method="POST", headers={"Content-Type": "application/json", "Authorization": "Bearer " + token})
    with urlopen(callback, timeout=5) as response:
        result = json.loads(response.read())
    return {"status": "completed", "idempotencyKey": idempotency_key, "taskId": self.request.id, "duplicate": str(result["duplicate"]).lower()}


@celery_app.task(bind=True, name="app.worker.artifact_scan", autoretry_for=(RuntimeError,), retry_backoff=True, retry_jitter=True, retry_kwargs={"max_retries": 2})
def artifact_scan(self, artifact_id: str, tenant_id: str, version: int, idempotency_key: str, download_path: str) -> dict[str, str]:
    """Scan quarantined artifact bytes using ClamAV and report result to Core API."""
    token = _worker_token()
    base = settings.worker_core_callback_url.rstrip("/")
    download_req = Request(base + download_path, method="GET", headers={"Authorization": "Bearer " + token})
    with urlopen(download_req, timeout=10) as resp:
        content = resp.read()
    scan_result = _scan_with_clamav(content)
    callback_payload = {
        "tenantId": tenant_id,
        "version": version,
        "idempotencyKey": idempotency_key,
        "result": scan_result,
    }
    callback_req = Request(
        f"{base}/internal/artifacts/{artifact_id}/scan-result",
        data=json.dumps(callback_payload).encode(),
        method="POST",
        headers={"Content-Type": "application/json", "Authorization": "Bearer " + token},
    )
    with urlopen(callback_req, timeout=10) as resp:
        _ = resp.read()
    return {"artifactId": artifact_id, "result": scan_result}


@celery_app.task(bind=True, name="app.worker.manuscript_review", autoretry_for=(RuntimeError,), retry_backoff=True, retry_jitter=True, retry_kwargs={"max_retries": 1})
def manuscript_review(self, job_id: str, work_id: str, workspace_id: str, subject: str, language: str = "pt-BR") -> dict[str, object]:
    """Run LanguageTool review chapter-by-chapter without modifying manuscript content."""
    token = _worker_token()
    base = settings.worker_core_callback_url.rstrip("/")
    headers = {
        "Content-Type": "application/json",
        "Authorization": "Bearer " + token,
        "X-Bear-Lore-Subject": subject,
        "X-Bear-Lore-Workspace-Id": workspace_id,
    }
    chapters_req = Request(f"{base}/internal/review/jobs/{job_id}/chapters", method="GET", headers=headers)
    with urlopen(chapters_req, timeout=10) as resp:
        job_data = json.loads(resp.read())
    if job_data.get("status") == "CANCELLED":
        return {"jobId": job_id, "status": "CANCELLED"}

    chapters = job_data.get("chapters") or []
    results = []
    processed = 0

    def post_progress(status: str, err_msg: str = "") -> None:
        prog_req = Request(
            f"{base}/internal/review/jobs/{job_id}/progress",
            data=json.dumps({"status": status, "processedChapters": processed, "results": results, "errorMessage": err_msg}).encode(),
            method="POST",
            headers=headers,
        )
        with urlopen(prog_req, timeout=10) as r:
            _ = r.read()

    post_progress("RUNNING")
    for ch in chapters:
        status_req = Request(f"{base}/internal/works/{work_id}/review/jobs/{job_id}", method="GET", headers=headers)
        with urlopen(status_req, timeout=5) as sr:
            if json.loads(sr.read()).get("status") == "CANCELLED":
                return {"jobId": job_id, "status": "CANCELLED"}
        text = (ch.get("plainText") or "").strip()
        matches = []
        if text:
            check_req = Request(
                f"{base}/internal/works/{work_id}/review/check",
                data=json.dumps({"text": text[:100000], "language": language}).encode(),
                method="POST",
                headers=headers,
            )
            with urlopen(check_req, timeout=12) as cr:
                check_res = json.loads(cr.read())
                matches = check_res.get("matches") or []
        results.append({"chapterId": ch.get("id"), "chapterTitle": ch.get("title"), "matches": matches})
        processed += 1
        post_progress("RUNNING")

    post_progress("COMPLETED")
    return {"jobId": job_id, "status": "COMPLETED", "processedChapters": processed}


@celery_app.task(bind=True, name="app.worker.artifact_purge", autoretry_for=(RuntimeError,), retry_backoff=True, retry_jitter=True, retry_kwargs={"max_retries": 2})
def artifact_purge(self, tenant_id: str, retention_hours: int = 720) -> dict[str, object]:
    """Purge expired trashed artifacts for a specific tenant."""
    token = _worker_token()
    base = settings.worker_core_callback_url.rstrip("/")
    req = Request(
        f"{base}/internal/artifacts/purge",
        data=json.dumps({"tenantId": tenant_id, "retentionHours": retention_hours}).encode(),
        method="POST",
        headers={"Content-Type": "application/json", "Authorization": "Bearer " + token},
    )
    with urlopen(req, timeout=15) as resp:
        return json.loads(resp.read())
