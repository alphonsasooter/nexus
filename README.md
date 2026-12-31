# Nexus — Phase 0-2 Starter (Setup + Auth Service)

## What's included
- Postgres schema (`services/auth/migrations/0001_init.sql`)
- Auth service in Go + Gin: register, login, refresh, JWT-protected `/me`
- Dockerfile for the auth service
- docker-compose for local dev (Postgres + auth-service)
- Kubernetes manifests (Deployment, Service, ConfigMap, Secret)

## Local setup (no Docker) — Phase 1

```bash
# 1. Install Go 1.22+, then from services/auth:
cd services/auth
go mod tidy          # downloads dependencies, generates go.sum

# 2. Start Postgres only
docker run --name nexus-pg -e POSTGRES_USER=nexus -e POSTGRES_PASSWORD=nexus_dev_pw \
  -e POSTGRES_DB=nexus -p 5432:5432 -d postgres:16-alpine

# 3. Run the migration
docker run --rm -v $(pwd)/migrations:/migrations --network host \
  migrate/migrate -path=/migrations \
  -database "postgres://nexus:nexus_dev_pw@localhost:5432/nexus?sslmode=disable" up
# (or just paste 0001_init.sql into psql / a GUI client like TablePlus)

# 4. Set env vars and run
export DATABASE_URL="postgres://nexus:nexus_dev_pw@localhost:5432/nexus?sslmode=disable"
export JWT_SECRET="dev_secret"
export PORT=8080
go run main.go
```

## Test it

```bash
# Register
curl -X POST localhost:8080/api/auth/register \
  -H "Content-Type: application/json" \
  -d '{"email":"a@b.com","password":"password123","display_name":"Alice"}'

# Login
curl -X POST localhost:8080/api/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"a@b.com","password":"password123"}'

# Use the access_token from the response above
curl localhost:8080/api/auth/me -H "Authorization: Bearer <access_token>"

# Refresh
curl -X POST localhost:8080/api/auth/refresh \
  -H "Content-Type: application/json" \
  -d '{"refresh_token":"<refresh_token>"}'
```

## Run everything with Docker Compose — Phase 4

```bash
docker-compose up --build
# auth-service now reachable at localhost:8081
```

## Run on Kubernetes — Phase 5

```bash
minikube start
eval $(minikube docker-env)          # build image directly into Minikube's Docker
docker build -t nexus/auth-service:latest ./services/auth

kubectl apply -f k8s/auth-deployment.yaml
kubectl get pods
kubectl port-forward svc/auth-service 8080:8080
```

## Next phases (not included yet — ask Claude to generate them)
- `services/orgs` — org + membership management
- `services/tasks` — projects/tasks CRUD
- `services/documents` — file upload + storage
- `services/rag` — chunking, embeddings, vector search, LLM generation
- OAuth (Google/GitHub) handlers added to `services/auth`
- Ingress manifest tying all services together
- React frontend
