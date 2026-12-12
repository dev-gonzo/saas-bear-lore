from __future__ import annotations

import logging
import threading
import time

from app.config import Settings

logger = logging.getLogger(__name__)

_lock = threading.Lock()
_last_request_at = 0.0


class OpenRouterThrottleUnavailable(OSError):
    """Kept for compatibility with callers."""


def wait_for_openrouter_slot(settings: Settings) -> None:
    """Pace OpenRouter requests in-process without Redis."""
    global _last_request_at
    interval = settings.openrouter_min_request_interval_seconds
    if interval <= 0:
        return

    with _lock:
        now = time.monotonic()
        elapsed = now - _last_request_at
        if _last_request_at > 0 and elapsed < interval:
            wait_seconds = interval - elapsed
            logger.info("OpenRouter request paced; waiting_ms=%d", round(wait_seconds * 1000))
            time.sleep(wait_seconds)
        _last_request_at = time.monotonic()
