import json
from urllib.parse import urlencode
from urllib.request import Request, urlopen
from celery import Celery

from app.config import get_settings

settings = get_settings()
celery_app = Celery("bear_lore_worker", broker=settings.redis_url, backend=settings.redis_url)
celery_app.conf.update(task_default_queue="bear-lore.technical", task_acks_late=True, task_time_limit=30, task_soft_time_limit=25, task_track_started=True, broker_connection_retry_on_startup=True)


@celery_app.task(bind=True, autoretry_for=(RuntimeError,), retry_backoff=True, retry_jitter=True, retry_kwargs={"max_retries": 2})
def technical_echo(self, idempotency_key: str, tenant_id: str = "11111111-1111-4111-8111-111111111111") -> dict[str, str]:
    """Technical, side-effect-free task used only to validate the worker pipeline."""
    if not idempotency_key:
        raise ValueError("idempotency_key is required")
    token_request = Request("http://keycloak:8080/realms/bear-lore/protocol/openid-connect/token", data=urlencode({"grant_type":"client_credentials","client_id":settings.worker_core_client_id,"client_secret":settings.worker_core_client_secret}).encode(), method="POST")
    with urlopen(token_request, timeout=5) as response: token = json.loads(response.read())["access_token"]
    payload = {"tenantId":tenant_id,"idempotencyKey":idempotency_key,"taskId":self.request.id,"status":"succeeded"}
    callback = Request(settings.worker_core_callback_url.rstrip("/")+"/internal/technical/jobs/callback", data=json.dumps(payload).encode(), method="POST", headers={"Content-Type":"application/json","Authorization":"Bearer "+token})
    with urlopen(callback, timeout=5) as response: result = json.loads(response.read())
    return {"status":"completed","idempotencyKey":idempotency_key,"taskId":self.request.id,"duplicate":str(result["duplicate"]).lower()}
