"""Celery worker for batch jobs (embedding backfills, bulk moderation).

The HTTP API never blocks on these: the Go backend only needs synchronous
moderation and search, so Celery is optional infrastructure.
"""

from __future__ import annotations

import os

from celery import Celery

from app.config import get_settings

settings = get_settings()

celery = Celery(
    "openforum",
    broker=settings.redis_url,
    backend=settings.redis_url,
)

celery.conf.update(
    task_serializer="json",
    result_serializer="json",
    accept_content=["json"],
    task_acks_late=True,
    worker_prefetch_multiplier=1,
    task_time_limit=int(os.getenv("OF_AI_TASK_TIME_LIMIT", "300")),
    timezone="UTC",
)


@celery.task(name="ai.moderate_batch", bind=True, max_retries=3)
def moderate_batch(self, items: list[dict]) -> list[dict]:
    """Moderate a batch of {"id": 1, "text": "..."} items."""
    from app.services.moderation import ModerationEngine

    engine = ModerationEngine(settings)
    out = []
    for item in items:
        decision = engine.moderate(str(item.get("text", "")), str(item.get("kind", "post")))
        out.append({"id": item.get("id"), "action": decision.action,
                    "score": decision.score, "reasons": decision.reasons})
    return out


@celery.task(name="ai.build_index", bind=True)
def build_index(self, documents: list[dict]) -> dict:
    """Rebuild the vector index from scratch (server-side only)."""
    from app.services.embedding import VectorIndex, build_embedder

    index = VectorIndex(build_embedder(settings))
    for doc in documents:
        index.upsert(int(doc["id"]), str(doc["text"]))
    return {"indexed": index.size}
