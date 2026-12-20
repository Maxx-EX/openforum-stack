"""Application settings for the OpenForum AI service.

Every value can be overridden with an environment variable; the defaults make
the service usable on a laptop without any model downloads.
"""

from functools import lru_cache
from typing import List

from pydantic import Field
from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(
        env_prefix="OF_AI_", env_file=".env", extra="ignore",
        protected_namespaces=("settings_",),
    )

    # Identity / networking
    host: str = "0.0.0.0"
    port: int = 8000
    log_level: str = "info"

    # Shared secret used by the Go backend in the X-Api-Key header.
    api_key: str = Field(default="", description="Shared secret; empty disables auth in dev")

    # Feature switches
    enable_transformer: bool = Field(
        default=False,
        description="Load sentence-transformers for real embeddings (heavy download).",
    )
    embedding_model: str = "sentence-transformers/all-MiniLM-L6-v2"
    embedding_dim: int = 384

    # Moderation thresholds (0-1). A score above block returns "block"; above
    # review returns "review". The Go layer always has the final say.
    block_threshold: float = 0.85
    review_threshold: float = 0.45

    # Optional Redis for caching embeddings and Celery broker.
    redis_url: str = "redis://localhost:6379/1"
    cache_embeddings: bool = True

    # Vector index
    index_dir: str = "./data/index"

    # Limits
    max_text_chars: int = 20000
    allowed_origins: List[str] = ["http://localhost:8080", "http://localhost:5173"]


@lru_cache
def get_settings() -> Settings:
    return Settings()
