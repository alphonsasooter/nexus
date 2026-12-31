"""
Nexus RAG service — fully local/free version.

Embeddings are computed locally with sentence-transformers.
Answer generation uses Ollama running in a separate container.

Ingests plain-text documents, chunks them, embeds each chunk,
and stores the vectors in Postgres using pgvector.

Queries retrieve similar chunks and ask the local LLM to answer
using the retrieved context.
"""

import os
import uuid
from typing import Optional

import asyncpg
import httpx
import jwt
from fastapi import FastAPI, Header, HTTPException
from pydantic import BaseModel
from sentence_transformers import SentenceTransformer


app = FastAPI(title="Nexus RAG Service (local)")

DATABASE_URL = os.environ["DATABASE_URL"]
JWT_SECRET = os.environ["JWT_SECRET"]

OLLAMA_URL = os.environ.get(
    "OLLAMA_URL",
    "http://ollama:11434",
).rstrip("/")

OLLAMA_MODEL = os.environ.get(
    "OLLAMA_MODEL",
    "llama3.2:1b",
)

CHUNK_SIZE = 800
CHUNK_OVERLAP = 150
TOP_K = 5

pool: Optional[asyncpg.Pool] = None
embedding_model: Optional[SentenceTransformer] = None


# ---------- Startup / shutdown ----------

@app.on_event("startup")
async def startup():
    global pool, embedding_model

    print("STARTUP: connecting to Postgres", flush=True)

    pool = await asyncpg.create_pool(
        DATABASE_URL,
        min_size=1,
        max_size=5,
    )

    print(
        "STARTUP: Postgres connected; loading embedding model on CPU",
        flush=True,
    )

    embedding_model = SentenceTransformer(
        "all-MiniLM-L6-v2",
        device="cpu",
    )

    print("STARTUP: embedding model loaded", flush=True)


@app.on_event("shutdown")
async def shutdown():
    global pool

    if pool is not None:
        await pool.close()
        pool = None


@app.get("/health")
async def health():
    return {"status": "ok"}


# ---------- Auth ----------

def verify_token(authorization: Optional[str]) -> dict:
    if not authorization or not authorization.startswith("Bearer "):
        raise HTTPException(
            status_code=401,
            detail="missing bearer token",
        )

    token = authorization.removeprefix("Bearer ")

    try:
        claims = jwt.decode(
            token,
            JWT_SECRET,
            algorithms=["HS256"],
        )
    except jwt.PyJWTError:
        raise HTTPException(
            status_code=401,
            detail="invalid or expired token",
        )

    if not claims.get("user_id"):
        raise HTTPException(
            status_code=401,
            detail="token is missing user_id",
        )

    return claims


async def require_org_member(user_id: str, org_id: str) -> str:
    async with pool.acquire() as conn:
        role = await conn.fetchval(
            """
            SELECT role
            FROM org_members
            WHERE org_id = $1 AND user_id = $2
            """,
            uuid.UUID(org_id),
            uuid.UUID(user_id),
        )

    if role is None:
        raise HTTPException(
            status_code=403,
            detail="not a member of this org",
        )

    return role


# ---------- Local embedding + generation ----------

def embed_text(text: str) -> list[float]:
    if embedding_model is None:
        raise HTTPException(
            status_code=503,
            detail="embedding model is not ready",
        )

    vec = embedding_model.encode(
        text,
        normalize_embeddings=True,
    )

    return vec.tolist()


async def chat_complete(system: str, user: str) -> str:
    prompt = f"{system}\n\n{user}"

    async with httpx.AsyncClient(timeout=120) as client:
        try:
            resp = await client.post(
                f"{OLLAMA_URL}/api/generate",
                json={
                    "model": OLLAMA_MODEL,
                    "prompt": prompt,
                    "stream": False,
                },
            )
        except httpx.ConnectError:
            raise HTTPException(
                status_code=502,
                detail=(
                    f"Could not reach Ollama at {OLLAMA_URL}. "
                    "Check that the ollama container is running. "
                    "To download the model, run: "
                    "docker exec -it nexus-ollama ollama pull "
                    f"{OLLAMA_MODEL}"
                ),
            )
        except httpx.TimeoutException:
            raise HTTPException(
                status_code=504,
                detail=(
                    "Ollama did not respond within 120 seconds. "
                    "Check the Ollama logs and available system resources."
                ),
            )
        except httpx.RequestError as exc:
            raise HTTPException(
                status_code=502,
                detail=f"Ollama request failed: {exc}",
            )

    if resp.status_code != 200:
        raise HTTPException(
            status_code=502,
            detail=f"Ollama error: {resp.text}",
        )

    return resp.json().get("response", "").strip()


def chunk_text(text: str) -> list[str]:
    """Fixed-size sliding-window chunker with overlap."""
    text = text.strip()

    if not text:
        return []

    chunks = []
    start = 0

    while start < len(text):
        end = start + CHUNK_SIZE
        chunks.append(text[start:end])
        start += CHUNK_SIZE - CHUNK_OVERLAP

    return chunks


def vector_literal(embedding: list[float]) -> str:
    """Serialize an embedding for a parameter cast to pgvector."""
    return "[" + ",".join(str(x) for x in embedding) + "]"


# ---------- Schemas ----------

class IngestRequest(BaseModel):
    org_id: str
    filename: str
    content: str


class QueryRequest(BaseModel):
    org_id: str
    question: str


# ---------- Endpoints ----------

@app.post("/api/rag/documents")
async def ingest_document(
    req: IngestRequest,
    authorization: Optional[str] = Header(None),
):
    claims = verify_token(authorization)
    user_id = claims["user_id"]

    await require_org_member(user_id, req.org_id)

    doc_id = str(uuid.uuid4())

    async with pool.acquire() as conn:
        await conn.execute(
            """
            INSERT INTO documents (
                id,
                org_id,
                filename,
                status,
                uploaded_by
            )
            VALUES ($1, $2, $3, 'pending', $4)
            """,
            uuid.UUID(doc_id),
            uuid.UUID(req.org_id),
            req.filename,
            uuid.UUID(user_id),
        )

        chunks = chunk_text(req.content)

        if not chunks:
            await conn.execute(
                """
                UPDATE documents
                SET status = 'failed'
                WHERE id = $1
                """,
                uuid.UUID(doc_id),
            )

            raise HTTPException(
                status_code=400,
                detail="content was empty after chunking",
            )

        for i, chunk in enumerate(chunks):
            embedding = embed_text(chunk)

            await conn.execute(
                """
                INSERT INTO document_chunks (
                    id,
                    document_id,
                    org_id,
                    chunk_index,
                    content,
                    embedding
                )
                VALUES ($1, $2, $3, $4, $5, $6::vector)
                """,
                uuid.uuid4(),
                uuid.UUID(doc_id),
                uuid.UUID(req.org_id),
                i,
                chunk,
                vector_literal(embedding),
            )

        await conn.execute(
            """
            UPDATE documents
            SET status = 'processed'
            WHERE id = $1
            """,
            uuid.UUID(doc_id),
        )

    return {
        "document_id": doc_id,
        "chunks_created": len(chunks),
        "status": "processed",
    }


@app.get("/api/rag/documents")
async def list_documents(
    org_id: str,
    authorization: Optional[str] = Header(None),
):
    claims = verify_token(authorization)

    await require_org_member(claims["user_id"], org_id)

    async with pool.acquire() as conn:
        rows = await conn.fetch(
            """
            SELECT id, filename, status, created_at
            FROM documents
            WHERE org_id = $1
            ORDER BY created_at DESC
            """,
            uuid.UUID(org_id),
        )

    return [dict(row) for row in rows]


@app.post("/api/rag/query")
async def query(
    req: QueryRequest,
    authorization: Optional[str] = Header(None),
):
    claims = verify_token(authorization)

    await require_org_member(
        claims["user_id"],
        req.org_id,
    )

    question_embedding = embed_text(req.question)

    async with pool.acquire() as conn:
        rows = await conn.fetch(
            """
            SELECT
                dc.content,
                dc.chunk_index,
                d.filename,
                d.id AS document_id,
                1 - (dc.embedding <=> $1::vector) AS similarity
            FROM document_chunks dc
            JOIN documents d ON d.id = dc.document_id
            WHERE dc.org_id = $2
            ORDER BY dc.embedding <=> $1::vector
            LIMIT $3
            """,
            vector_literal(question_embedding),
            uuid.UUID(req.org_id),
            TOP_K,
        )

    if not rows:
        return {
            "answer": (
                "No documents have been uploaded for this org yet, "
                "so I have nothing to search."
            ),
            "sources": [],
        }

    context = "\n\n---\n\n".join(
        (
            f"[Source: {row['filename']}, "
            f"chunk {row['chunk_index']}]\n"
            f"{row['content']}"
        )
        for row in rows
    )

    system_prompt = (
        "Answer the question using only the context below. "
        "State the specific facts from the context "
        "(numbers, dates, rules) directly in one or two sentences. "
        "Do not describe where the information is located. "
        "If the context does not contain the answer, reply exactly: "
        "I don't know based on the provided documents."
    )

    user_prompt = (
        f"Context:\n{context}\n\n"
        f"Question: {req.question}\n\n"
        "Answer:"
    )

    answer = await chat_complete(
        system_prompt,
        user_prompt,
    )

    sources = [
        {
            "document_id": str(row["document_id"]),
            "filename": row["filename"],
            "chunk_index": row["chunk_index"],
            "similarity": round(
                float(row["similarity"]),
                4,
            ),
        }
        for row in rows
    ]

    return {
        "answer": answer,
        "sources": sources,
    }

class SearchRequest(BaseModel):
    org_id: str
    question: str
    top_k: int = 3


@app.post("/api/rag/search")
async def search(req: SearchRequest, authorization: Optional[str] = Header(None)):
    claims = verify_token(authorization)
    await require_org_member(claims["user_id"], req.org_id)

    question_embedding = embed_text(req.question)

    async with pool.acquire() as conn:
        rows = await conn.fetch(
            """SELECT dc.content, dc.chunk_index, d.filename,
                      1 - (dc.embedding <=> $1::vector) AS similarity
               FROM document_chunks dc
               JOIN documents d ON d.id = dc.document_id
               WHERE dc.org_id = $2
               ORDER BY dc.embedding <=> $1::vector
               LIMIT $3""",
            vector_literal(question_embedding), uuid.UUID(req.org_id), req.top_k,
        )

    return {
        "chunks": [
            {
                "filename": r["filename"],
                "chunk_index": r["chunk_index"],
                "content": r["content"],
                "similarity": round(float(r["similarity"]), 4),
            }
            for r in rows
        ]
    }