# RAG Service — Local/Free Version (Windows Setup & Test Guide)

No API key, no billing, no internet dependency once set up. Embeddings run
locally on CPU inside the rag-service container (sentence-transformers).
Answer generation runs locally too, via Ollama (a free local LLM runner) in
its own container.

**Trade-off vs. the OpenAI version:** slower per-request (especially the
first query, since the model loads), and answer quality from a small local
model (`llama3.2:1b`, ~1.3GB) is noticeably weaker than GPT-4o-mini. That's
expected — it's still a complete, correct RAG pipeline end to end, which is
what matters for learning/portfolio purposes.

## 1. No .env needed this time

You can skip the OpenAI key setup entirely. If you still have an old `.env`
file with a key in it, it's simply ignored now — no harm leaving it there.

## 2. Wipe the database again (vector dimension changed: 1536 → 384)

```powershell
cd C:\Users\Hp\Downloads\nexus
docker-compose down -v
```

## 3. Rebuild and start everything

```powershell
docker-compose up --build
```

**This first build will take a while** — it's downloading a `torch` CPU
wheel (~200MB) plus the sentence-transformers library into the rag-service
image. Grab a coffee. Subsequent builds are much faster since Docker caches
these layers.

Watch for:
```
nexus-rag     | INFO:     Application startup complete.
nexus-rag     | INFO:     Uvicorn running on http://0.0.0.0:8080
nexus-ollama  | ...
```

## 4. Pull the LLM model into Ollama (one-time, ~1.3GB download)

In a **new terminal**, once `nexus-ollama` is running:

```powershell
docker exec -it nexus-ollama ollama pull llama3.2:1b
```

This downloads once and is cached in a Docker volume — you won't need to
pull it again on future restarts, only if you run `docker-compose down -v`
again (which also wipes Ollama's volume).

Wait for it to finish (progress bar in terminal), then confirm:
```powershell
docker exec -it nexus-ollama ollama list
```
You should see `llama3.2:1b` listed.

## 5. Rebuild your test data

```powershell
$reg = Invoke-RestMethod -Uri "http://localhost:8081/api/auth/register" -Method Post -ContentType "application/json" -Body (@{ email = "a@b.com"; password = "password123"; display_name = "Alice" } | ConvertTo-Json)
$headers = @{ Authorization = "Bearer $($reg.access_token)" }

$org = Invoke-RestMethod -Uri "http://localhost:8082/api/orgs" -Method Post -Headers $headers -Body (@{ name = "Acme Inc"; slug = "acme" } | ConvertTo-Json) -ContentType "application/json"
$orgId = $org.id
$orgId
```

## 6. Upload a document

```powershell
$doc = Invoke-RestMethod -Uri "http://localhost:8084/api/rag/documents" -Method Post -Headers $headers -ContentType "application/json" -Body (@{ org_id = $orgId; filename = "company-handbook.txt"; content = "Nexus Inc was founded in 2024. Our refund policy allows returns within 30 days of purchase, no questions asked. Employees get unlimited PTO but must take at least 10 days per year. The engineering team uses Go for backend services and Python for AI/ML workloads." } | ConvertTo-Json)
$doc
```

The **first** call here will be slow (10-30 seconds) — the embedding model
loads into memory on first use. After that, it's fast.

## 7. Ask a question

```powershell
$answer = Invoke-RestMethod -Uri "http://localhost:8084/api/rag/query" -Method Post -Headers $headers -ContentType "application/json" -Body (@{ org_id = $orgId; question = "What is the refund policy?" } | ConvertTo-Json)
$answer.answer
$answer.sources
```

This one will also take a bit (the local LLM generating a response on CPU
is much slower than a hosted API — expect 10-60 seconds depending on your
machine). Be patient; `Invoke-RestMethod` will just sit there until it's
done, that's normal.

The answer should reference the 30-day refund policy, pulled from your
uploaded text.

## Troubleshooting

**"Could not reach Ollama" error** → the model wasn't pulled yet, or
Ollama is still starting. Run step 4 again and wait for it to complete.

**Query takes a very long time / seems stuck** → normal for CPU-only local
LLM inference, especially on a laptop. If it's been more than 2-3 minutes,
check `docker-compose logs rag-service` and `docker-compose logs ollama`
for errors.

**Low RAM / slow laptop** → `llama3.2:1b` is already one of the smallest
usable models. If it's too slow, you can try an even smaller one:
```powershell
docker exec -it nexus-ollama ollama pull qwen2.5:0.5b
```
Then update `OLLAMA_MODEL: llama3.2:1b` to `OLLAMA_MODEL: qwen2.5:0.5b` in
`docker-compose.yml` and run `docker-compose up -d rag-service` to restart
just that one service with the new setting.

## What this proves
- Full RAG pipeline with zero external dependencies or cost
- Local embedding generation (sentence-transformers)
- Local LLM inference (Ollama)
- Same retrieval/grounding logic as the hosted version — this is a drop-in
  swap of the AI backend, nothing else changed

## Next
- Kubernetes deployment of all five services (adds `ollama` as a Deployment
  with persistent storage for the model)
- The `/chat` AI Assistant endpoint combining RAG + structured task/org data
