import json
import time
from dataclasses import dataclass
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen

from app.config import Settings


class GatewayError(Exception):
    """A safe, content-free gateway failure."""


@dataclass(frozen=True)
class Completion:
    output: str
    model: str
    latency_ms: int
    retries: int


class LiteLLMClient:
    def __init__(self, settings: Settings):
        self._settings = settings

    def complete_mock(self, prompt: str) -> Completion:
        payload = json.dumps({"model": self._settings.litellm_model, "messages": [{"role": "user", "content": prompt}], "temperature": 0}).encode()
        last_error: Exception | None = None
        for attempt in range(self._settings.litellm_max_retries + 1):
            started = time.monotonic()
            request = Request(
                f"{self._settings.litellm_url.rstrip('/')}/v1/chat/completions",
                data=payload,
                method="POST",
                headers={"Content-Type": "application/json", "Authorization": f"Bearer {self._settings.litellm_master_key}"},
            )
            try:
                with urlopen(request, timeout=self._settings.litellm_timeout_seconds) as response:
                    body = json.loads(response.read())
                output = body["choices"][0]["message"]["content"]
                return Completion(output=output, model=self._settings.litellm_model, latency_ms=int((time.monotonic() - started) * 1000), retries=attempt)
            except (HTTPError, URLError, TimeoutError, KeyError, json.JSONDecodeError) as error:
                last_error = error
        raise GatewayError("gateway unavailable") from last_error
