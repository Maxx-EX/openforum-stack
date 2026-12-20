"""Small, dependency-free NLP helpers: summarisation and tag extraction."""

from __future__ import annotations

import re
from collections import Counter
from typing import List

SENTENCE_RE = re.compile(r"[^。！？.!?\n]+[。！？.!?]?")
WORD_RE = re.compile(r"[A-Za-z][A-Za-z\-]{2,}|[\u4e00-\u9fff]{2,6}")

STOPWORDS = {
    "the", "and", "for", "that", "this", "with", "you", "your", "have", "from",
    "are", "was", "were", "but", "not", "can", "will", "just", "about", "into",
    "they", "them", "there", "here", "what", "when", "how", "why", "which",
    "我们", "你们", "他们", "这个", "那个", "什么", "怎么", "可以", "已经", "因为",
    "所以", "但是", "如果", "还是", "就是", "一个", "没有", "自己", "现在",
}


def summarize(text: str, max_sentences: int = 3) -> str:
    """Extractive summary: rank sentences by keyword density and position."""
    sentences = [s.strip() for s in SENTENCE_RE.findall(text) if len(s.strip()) > 12]
    if len(sentences) <= max_sentences:
        return " ".join(sentences)
    freq = Counter(
        w.lower() for w in WORD_RE.findall(text) if w.lower() not in STOPWORDS
    )
    scored = []
    for idx, sentence in enumerate(sentences):
        words = [w.lower() for w in WORD_RE.findall(sentence)]
        if not words:
            continue
        density = sum(freq[w] for w in words) / (len(words) ** 0.5)
        position_bonus = 1.2 if idx == 0 else (1.08 if idx == len(sentences) - 1 else 1.0)
        scored.append((density * position_bonus, idx, sentence))
    scored.sort(reverse=True)
    chosen = sorted(scored[:max_sentences], key=lambda t: t[1])
    return " ".join(s[2] for s in chosen)


def extract_tags(title: str, body: str = "", limit: int = 5) -> List[str]:
    """Keyword extraction using frequency with a title boost."""
    title_words = [w.lower() for w in WORD_RE.findall(title)]
    body_words = [w.lower() for w in WORD_RE.findall(body)]
    counts: Counter[str] = Counter()
    for w in body_words:
        if w not in STOPWORDS and len(w) > 2:
            counts[w] += 1
    for w in title_words:
        if w not in STOPWORDS and len(w) > 2:
            counts[w] += 4
    # Prefer multi-character CJK terms over single characters.
    ranked = [w for w, _ in counts.most_common(limit * 4) if len(w) >= 2]
    return ranked[:limit]
