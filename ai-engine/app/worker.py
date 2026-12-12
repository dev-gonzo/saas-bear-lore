import json
import hashlib
import logging
import os
import socket
import struct
import time
import uuid
from concurrent.futures import ThreadPoolExecutor
from urllib.error import HTTPError
from urllib.request import Request, urlopen

from app.config import get_settings

settings = get_settings()
logger = logging.getLogger(__name__)
_executor = ThreadPoolExecutor(max_workers=2, thread_name_prefix="bear-lore-ai")


class _TaskRequest:
    def __init__(self, task_id: str) -> None:
        self.id = task_id
        self.retries = 0


class _TaskContext:
    def __init__(self, task_id: str, max_retries: int = 0) -> None:
        self.request = _TaskRequest(task_id)
        self.max_retries = max_retries


class _QueuedHandle:
    def __init__(self, task_id: str) -> None:
        self.id = task_id


def _local_task(max_retries: int = 0):
    def decorator(fn):
        def delay(**kwargs):
            task_id = str(uuid.uuid4())
            ctx = _TaskContext(task_id, max_retries=max_retries)
            _executor.submit(fn, ctx, **kwargs)
            return _QueuedHandle(task_id)

        fn.delay = delay
        return fn

    return decorator


def _worker_token() -> str:
    return "desktop-local"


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


@_local_task(max_retries=2)
def technical_echo(self, idempotency_key: str, tenant_id: str = "11111111-1111-4111-8111-111111111111") -> dict[str, str]:
    """Technical, side-effect-free task used only to validate the worker pipeline."""
    if not idempotency_key:
        raise ValueError("idempotency_key is required")
    token = _worker_token()
    token_issued_at = time.monotonic()
    payload = {"tenantId": tenant_id, "idempotencyKey": idempotency_key, "taskId": self.request.id, "status": "succeeded"}
    callback = Request(settings.worker_core_callback_url.rstrip("/") + "/internal/technical/jobs/callback", data=json.dumps(payload).encode(), method="POST", headers={"Content-Type": "application/json", "Authorization": "Bearer " + token})
    with urlopen(callback, timeout=5) as response:
        result = json.loads(response.read())
    return {"status": "completed", "idempotencyKey": idempotency_key, "taskId": self.request.id, "duplicate": str(result["duplicate"]).lower()}


@_local_task(max_retries=2)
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


@_local_task(max_retries=1)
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


@_local_task(max_retries=0)
def contextualize_work_job(
    self,
    job_id: str,
) -> dict[str, object]:
    """Run chapter contextualization asynchronously chapter-by-chapter via Celery worker."""
    from app.contextualizer import consolidate_work_context, contextualize_chapter_with_llm
    from app.embeddings import embed_texts
    from app.gateway import LiteLLMClient

    if len(settings.contextualization_system_key) < 32:
        raise RuntimeError("contextualization system credential is not configured")

    base = settings.worker_core_callback_url.rstrip("/")
    headers = {
        "Content-Type": "application/json",
        "X-Bear-Lore-System-Key": settings.contextualization_system_key,
    }

    chapters_req = Request(f"{base}/internal/contextualize-jobs/{job_id}/chapters", method="GET", headers=headers)
    with urlopen(chapters_req, timeout=15) as resp:
        job_data = json.loads(resp.read())
    if job_data.get("status") == "CANCELLED":
        return {"jobId": job_id, "status": "CANCELLED"}

    work_title = job_data.get("workTitle") or ""
    work_authors = job_data.get("workAuthors") or []
    chapters = job_data.get("chapters") or []
    gateway = LiteLLMClient(settings)
    llm_model = settings.contextualization_model if settings.ai_engine_mode == "live" else "local-context"

    def post_progress(status: str, current_title: str = "", err_msg: str = "") -> None:
        prog_req = Request(
            f"{base}/internal/contextualize-jobs/{job_id}/progress",
            data=json.dumps({"status": status, "currentChapterTitle": current_title, "errorMessage": err_msg}).encode(),
            method="POST",
            headers=headers,
        )
        with urlopen(prog_req, timeout=10) as r:
            _ = r.read()

    post_progress("RUNNING")
    processed = 0
    try:
        for ch in chapters:
            status_req = Request(f"{base}/internal/contextualize-jobs/{job_id}/status", method="GET", headers=headers)
            with urlopen(status_req, timeout=10) as sr:
                if json.loads(sr.read()).get("status") == "CANCELLED":
                    return {"jobId": job_id, "status": "CANCELLED"}

            ch_id = ch.get("id") or ""
            ch_title = ch.get("title") or "Capítulo"
            ch_text = (ch.get("text") or "").strip()
            ch_sha = ch.get("contentSha256") or ""
            already_ready = bool(ch.get("alreadyReady"))

            post_progress("RUNNING", ch_title)
            force_reprocess = bool(job_data.get("force"))
            if not ch_text and force_reprocess:
                raise RuntimeError(f"Force reprocessing cannot skip an empty chapter: {ch_title}")
            if not ch_text or (not force_reprocess and already_ready):
                res_payload = {
                    "sectionId": ch_id,
                    "chapterTitle": ch_title,
                    "contentSha256": ch_sha,
                    "skipped": True,
                    "result": {},
                }
            else:
                # Candidate staging remains part of the durable callback contract;
                # entity discovery itself is performed by the full-chapter LLM prompt.
                candidates: list[dict[str, object]] = []
                staging_url = f"{base}/internal/contextualize-jobs/{job_id}/staging/{ch_id}"
                stage_req = Request(
                    staging_url,
                    data=json.dumps({"contentSha256": ch_sha, "entities": candidates}).encode(),
                    method="POST",
                    headers=headers,
                )
                with urlopen(stage_req, timeout=15) as sr:
                    _ = sr.read()
                get_stage = Request(staging_url, method="GET", headers=headers)
                with urlopen(get_stage, timeout=15) as sr:
                    staged = json.loads(sr.read())
                if staged.get("status") != "PENDING" or staged.get("contentSha256") != ch_sha:
                    raise RuntimeError("Core returned stale or unconfirmed entity candidates")
                staged_entities = staged.get("entities")
                if not isinstance(staged_entities, list):
                    raise RuntimeError("Core returned invalid staged entity candidates")

                ai_res = contextualize_chapter_with_llm(
                    ch_title,
                    ch_text,
                    gateway,
                    llm_model,
                    work_title,
                    work_authors,
                    staged_entities,
                    chapter_id=ch_id,
                )
                for offset in range(0, len(ai_res["chunks"]), 32):
                    batch = ai_res["chunks"][offset : offset + 32]
                    vectors, embedding_model = embed_texts([chunk["content"] for chunk in batch], settings, "document")
                    for chunk, vector in zip(batch, vectors):
                        chunk["embedding"] = vector
                        chunk["embeddingModel"] = embedding_model
                res_payload = {
                    "sectionId": ch_id,
                    "chapterTitle": ch_title,
                    "contentSha256": ch_sha,
                    "skipped": False,
                    "result": ai_res,
                }

            cb_req = Request(
                f"{base}/internal/contextualize-jobs/{job_id}/chapter-result",
                data=json.dumps(res_payload).encode(),
                method="POST",
                headers=headers,
            )
            try:
                with urlopen(cb_req, timeout=20) as cr:
                    _ = cr.read()
            except HTTPError as exc:
                # Core error bodies contain only a stable problem code/title and correlation ID.
                detail = exc.read(4096).decode("utf-8", errors="replace")
                raise RuntimeError(f"core chapter-result callback rejected (HTTP {exc.code}): {detail}") from exc
            processed += 1

        post_progress("RUNNING", "Consolidando entidades, eventos e relacionamentos")
        source_req = Request(f"{base}/internal/contextualize-jobs/{job_id}/consolidation-source", method="GET", headers=headers)
        with urlopen(source_req, timeout=30) as sr:
            consolidation_source = json.loads(sr.read())
        consolidated = consolidate_work_context(consolidation_source.get("chapters") or [], gateway, llm_model)
        source_hash = hashlib.sha256(json.dumps(consolidation_source.get("chapters") or [], sort_keys=True, ensure_ascii=False).encode("utf-8")).hexdigest()
        consolidated["sourceHash"] = source_hash
        consolidation_req = Request(
            f"{base}/internal/contextualize-jobs/{job_id}/consolidation-result",
            data=json.dumps(consolidated).encode(),
            method="POST",
            headers=headers,
        )
        with urlopen(consolidation_req, timeout=30) as cr:
            _ = cr.read()

        post_progress("COMPLETED")
        return {"jobId": job_id, "status": "COMPLETED", "processedChapters": processed}
    except Exception as exc:
        # Keep the durable Core job active while Celery performs its configured
        # retry; mark it failed only after the final attempt so the retry can
        # still stage candidates and post a validated chapter result.
        if self.request.retries >= self.max_retries:
            try:
                post_progress("FAILED", err_msg=str(exc)[:300])
            except Exception:
                logger.exception("Could not report contextualization job failure for job %s", job_id)
        raise


@_local_task(max_retries=2)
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
