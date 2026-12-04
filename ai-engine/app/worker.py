from celery import Celery

from app.config import get_settings

settings = get_settings()
celery_app = Celery("bear_lore_worker", broker=settings.redis_url, backend=settings.redis_url)
celery_app.conf.update(task_default_queue="bear-lore.technical", task_acks_late=True, task_time_limit=30, task_soft_time_limit=25, task_track_started=True, broker_connection_retry_on_startup=True)


@celery_app.task(bind=True, autoretry_for=(RuntimeError,), retry_backoff=True, retry_jitter=True, retry_kwargs={"max_retries": 2})
def technical_echo(self, idempotency_key: str) -> dict[str, str]:
    """Technical, side-effect-free task used only to validate the worker pipeline."""
    if not idempotency_key:
        raise ValueError("idempotency_key is required")
    return {"status": "completed", "idempotencyKey": idempotency_key, "taskId": self.request.id}
