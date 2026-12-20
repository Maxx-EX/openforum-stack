"""Request/response models shared by the API and workers."""

from typing import List, Literal, Optional

from pydantic import BaseModel, Field


class ModerateRequest(BaseModel):
    kind: Literal["post", "comment", "message", "profile", "certification", "channel"] = "post"
    text: str = Field(min_length=1)
    lang: Optional[str] = None


class CategoryScore(BaseModel):
    category: str
    score: float


class ModerateResponse(BaseModel):
    action: Literal["allow", "review", "block"]
    score: float
    reasons: List[str] = Field(default_factory=list)
    categories: List[CategoryScore] = Field(default_factory=list)
    model: str


class EmbedRequest(BaseModel):
    texts: List[str] = Field(min_length=1, max_length=64)


class EmbedResponse(BaseModel):
    vectors: List[List[float]]
    dim: int
    model: str


class SearchRequest(BaseModel):
    query: str
    documents: List[str] = Field(default_factory=list)
    top_k: int = Field(default=5, ge=1, le=50)


class SearchHit(BaseModel):
    index: int
    score: float
    text: str


class SearchResponse(BaseModel):
    hits: List[SearchHit]
    model: str


class SummarizeRequest(BaseModel):
    text: str
    max_sentences: int = Field(default=3, ge=1, le=10)


class SummarizeResponse(BaseModel):
    summary: str


class TagRequest(BaseModel):
    title: str
    body: str = ""
    limit: int = Field(default=5, ge=1, le=10)


class TagResponse(BaseModel):
    tags: List[str]


class HealthResponse(BaseModel):
    status: str
    version: str
    embedder: str
    transformer: bool
    uptime_seconds: float
