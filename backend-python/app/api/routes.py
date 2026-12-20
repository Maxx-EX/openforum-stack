"""HTTP API for the OpenForum AI service."""

from __future__ import annotations

import time

from fastapi import APIRouter, Depends

from app import __version__
from app.config import get_settings
from app.deps import require_api_key
from app.models.schemas import (
    EmbedRequest,
    EmbedResponse,
    HealthResponse,
    ModerateRequest,
    ModerateResponse,
    SearchRequest,
    SearchResponse,
    SummarizeRequest,
    SummarizeResponse,
    TagRequest,
    TagResponse,
)
from app.services.embedding import VectorIndex, build_embedder, rank_texts
from app.services.moderation import ModerationEngine
from app.services.text import extract_tags, summarize

router = APIRouter()

_settings = get_settings()
_embedder = build_embedder(_settings)
_moderator = ModerationEngine(_settings)
_index = VectorIndex(_embedder)
_started = time.time()


def get_index() -> VectorIndex:
    return _index


def get_moderator() -> ModerationEngine:
    return _moderator


def get_embedder():
    return _embedder


@router.get("/healthz", response_model=HealthResponse, tags=["ops"])
async def healthz() -> HealthResponse:
    return HealthResponse(
        status="ok",
        version=__version__,
        embedder=_embedder.name,
        transformer=_settings.enable_transformer,
        uptime_seconds=round(time.time() - _started, 1),
    )


@router.post("/v1/moderate", response_model=ModerateResponse, tags=["ai"],
             dependencies=[Depends(require_api_key)])
async def moderate(req: ModerateRequest) -> ModerateResponse:
    decision = get_moderator().moderate(req.text, req.kind)
    return ModerateResponse(
        action=decision.action,
        score=decision.score,
        reasons=decision.reasons,
        categories=decision.categories,
        model=decision.model,
    )


@router.post("/v1/embed", response_model=EmbedResponse, tags=["ai"],
             dependencies=[Depends(require_api_key)])
async def embed(req: EmbedRequest) -> EmbedResponse:
    vectors = get_embedder().encode(req.texts)
    return EmbedResponse(vectors=vectors, dim=len(vectors[0]) if vectors else 0,
                         model=get_embedder().name)


@router.post("/v1/search", response_model=SearchResponse, tags=["ai"],
             dependencies=[Depends(require_api_key)])
async def search(req: SearchRequest) -> SearchResponse:
    if req.documents:
        hits = rank_texts(req.query, req.documents, get_embedder(), req.top_k)
    else:
        hits = get_index().search(req.query, req.top_k)
    return SearchResponse(hits=hits, model=get_embedder().name)


@router.post("/v1/index", tags=["ai"], dependencies=[Depends(require_api_key)])
async def index_upsert(docs: list[dict]):
    """Upsert documents ({"id": 1, "text": "..."}) into the in-memory index."""
    idx = get_index()
    n = 0
    for doc in docs:
        if "id" not in doc or "text" not in doc:
            continue
        idx.upsert(int(doc["id"]), str(doc["text"]))
        n += 1
    return {"indexed": n, "size": idx.size}


@router.delete("/v1/index/{doc_id}", tags=["ai"], dependencies=[Depends(require_api_key)])
async def index_delete(doc_id: int):
    get_index().remove(doc_id)
    return {"deleted": doc_id, "size": get_index().size}


@router.post("/v1/summarize", response_model=SummarizeResponse, tags=["ai"],
             dependencies=[Depends(require_api_key)])
async def summarise(req: SummarizeRequest) -> SummarizeResponse:
    return SummarizeResponse(summary=summarize(req.text, req.max_sentences))


@router.post("/v1/tags", response_model=TagResponse, tags=["ai"],
             dependencies=[Depends(require_api_key)])
async def tags(req: TagRequest) -> TagResponse:
    return TagResponse(tags=extract_tags(req.title, req.body, req.limit))
