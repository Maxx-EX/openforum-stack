"""OpenForum AI service entry point.

Runs FastAPI under uvicorn. The service is stateless except for the optional
in-memory vector index, so it scales horizontally behind the reverse proxy.
"""

from __future__ import annotations

import logging
import os

from fastapi import FastAPI
from fastapi.middleware.cors import CORSMiddleware

from app import __version__
from app.api.routes import router
from app.config import get_settings

settings = get_settings()

logging.basicConfig(
    level=getattr(logging, settings.log_level.upper(), logging.INFO),
    format='{"level":"%(levelname)s","time":"%(asctime)s","logger":"%(name)s","message":"%(message)s"}',
)

app = FastAPI(
    title="OpenForum AI",
    version=__version__,
    description="Moderation, embeddings and semantic search for OpenForum.",
    docs_url="/docs" if os.getenv("OF_AI_DOCS", "1") == "1" else None,
    redoc_url=None,
)

app.add_middleware(
    CORSMiddleware,
    allow_origins=settings.allowed_origins,
    allow_credentials=False,
    allow_methods=["GET", "POST", "DELETE"],
    allow_headers=["X-Api-Key", "Content-Type"],
)

app.include_router(router)


@app.on_event("startup")
async def check_startup_safety() -> None:
    """Refuse to run in production without a shared secret."""
    env = os.getenv("OF_APP_ENV", "dev")
    if env == "production" and not settings.api_key:
        raise RuntimeError("OF_AI_API_KEY must be set in production")
    logging.getLogger("openforum.ai").info(
        "started version=%s embedder_transformer=%s", __version__, settings.enable_transformer
    )


if __name__ == "__main__":  # pragma: no cover
    import uvicorn

    uvicorn.run("app.main:app", host=settings.host, port=settings.port,
                log_level=settings.log_level)
