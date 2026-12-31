# Nexus on Kubernetes (Minikube) — Windows Guide

Deploys the whole stack (Postgres, auth, orgs, tasks, rag, chat, Ollama)
to a local Kubernetes cluster, reachable through one Ingress address.

## 0. Install the tools (once)

```powershell
winget install Kubernetes.minikube
winget install Kubernetes.kubectl
```
Close and reopen PowerShell, then check:
```powershell
minikube version
kubectl version --client
```

## 1. Free up memory FIRST

Minikube and Docker Compose together will not fit in your RAM. Stop the
Compose stack (this keeps your Compose data; it does NOT use -v):

```powershell
cd C:\Users\Hp\Downloads\nexus
docker-compose down
```
Close other heavy programs (browsers with many tabs, etc.).

## 2. Start the cluster

```powershell
minikube start --driver=docker --memory=6144 --cpus=4
minikube addons enable ingress
kubectl get nodes
```
The node should show `Ready`. The ingress addon downloads images, so a
slow network may need a retry of `minikube addons enable ingress`.

## 3. Load your images into the cluster

Minikube has its own Docker daemon, so it can't see the images you built
with Compose. Copy them over (the Ollama one is ~4GB, so this takes a while):

```powershell
docker images | findstr nexus
minikube image load nexus-auth-service:latest
minikube image load nexus-orgs-service:latest
minikube image load nexus-tasks-service:latest
minikube image load nexus-rag-service:latest
minikube image load nexus-chat-service:latest
minikube image load pgvector/pgvector:pg16
minikube image load postgres:16-alpine
minikube image load ollama/ollama:latest
minikube image ls | findstr -i "nexus pgvector ollama postgres"
```
If a `minikube image load` command says the image doesn't exist, the
`docker images` line above will show the exact name to use.

## 4. Remove the old Phase-0 manifest (if present)

An early version of this project left `k8s\auth-deployment.yaml`. This
guide doesn't use it:
```powershell
Remove-Item k8s\auth-deployment.yaml -ErrorAction SilentlyContinue
```

## 5. Create the namespace and the migrations ConfigMap

```powershell
kubectl apply -f k8s\nexus\00-namespace-config.yaml
kubectl create configmap nexus-migrations -n nexus `
  --from-file=services\auth\migrations `
  --from-file=services\orgs\migrations `
  --from-file=services\tasks\migrations `
  --from-file=services\rag\migrations
kubectl describe configmap nexus-migrations -n nexus | findstr ".sql"
```
You should see four `.sql` files (0001, 0002, 0003, 0004).

## 6. Deploy everything

```powershell
kubectl apply -f k8s\nexus\
kubectl get pods -n nexus
```
Watch them come up (Ctrl+C to stop watching):
```powershell
kubectl get pods -n nexus -w
```
Expected end state: `postgres-0`, `ollama`, `auth-service` (x2),
`orgs-service`, `tasks-service`, `rag-service`, `chat-service` all
`Running`/`1/1`, and `migrate-...` showing `Completed`. The rag pod is
slowest (it loads the embedding model first, and re-downloads it once
since this cluster has its own cache).

If a pod is stuck, inspect it:
```powershell
kubectl describe pod <pod-name> -n nexus
kubectl logs <pod-name> -n nexus
```

## 7. Pull the LLM model into the cluster's Ollama

The cluster has its own model storage, so pull again (~2GB; re-run if the
network drops, it resumes):
```powershell
kubectl exec -n nexus deploy/ollama -- ollama pull llama3.2:3b
kubectl exec -n nexus deploy/ollama -- ollama list
```

## 8. Open the front door

In a **separate terminal that stays open**:
```powershell
kubectl port-forward -n ingress-nginx svc/ingress-nginx-controller 8090:80
```
Everything is now at `http://localhost:8090/api/...` (auth, orgs, tasks,
rag, chat), all routed by the Ingress.

## 9. Test the whole flow

```powershell
$base = "http://localhost:8090"
$reg = Invoke-RestMethod -Uri "$base/api/auth/register" -Method Post -ContentType "application/json" -Body (@{ email = "k@b.com"; password = "password123"; display_name = "Kube" } | ConvertTo-Json)
$headers = @{ Authorization = "Bearer $($reg.access_token)" }
$org = Invoke-RestMethod -Uri "$base/api/orgs" -Method Post -Headers $headers -ContentType "application/json" -Body (@{ name = "Kube Co"; slug = "kube" } | ConvertTo-Json)
$orgId = $org.id
$orgId
```

Upload a document, add a project and task, then ask the assistant:
```powershell
Invoke-RestMethod -Uri "$base/api/rag/documents" -Method Post -Headers $headers -ContentType "application/json" -Body (@{ org_id = $orgId; filename = "handbook.txt"; content = "Our refund policy allows returns within 30 days of purchase, no questions asked." } | ConvertTo-Json)

$project = Invoke-RestMethod -Uri "$base/api/tasks/projects" -Method Post -Headers $headers -ContentType "application/json" -Body (@{ org_id = $orgId; name = "Launch"; description = "Go live" } | ConvertTo-Json)
Invoke-RestMethod -Uri "$base/api/tasks/projects/$($project.id)/tasks" -Method Post -Headers $headers -ContentType "application/json" -Body (@{ title = "Write release notes" } | ConvertTo-Json) | Out-Null

$chat = Invoke-RestMethod -Uri "$base/api/chat" -Method Post -Headers $headers -ContentType "application/json" -Body (@{ org_id = $orgId; question = "What open tasks are in the Launch project, and what is our refund policy?" } | ConvertTo-Json)
$chat.answer
```
(Access tokens last 15 minutes. After that, log in again with
`/api/auth/login` instead of registering.)

## 10. Try the Kubernetes features

```powershell
# Scale the tasks service to 3 copies, watch them appear
kubectl scale deployment tasks-service -n nexus --replicas=3
kubectl get pods -n nexus -l app=tasks-service

# Kill an auth pod and watch Kubernetes replace it automatically
kubectl delete pod -n nexus -l app=auth-service --wait=false
kubectl get pods -n nexus -l app=auth-service

# Scale back down to save memory
kubectl scale deployment tasks-service -n nexus --replicas=1
```

## Everyday commands

```powershell
minikube stop                 # shut the cluster down (keeps your data)
minikube start                # bring it back later
kubectl get pods -n nexus     # status of everything
kubectl logs deploy/chat-service -n nexus
minikube delete               # wipe the whole cluster (removes data too)
```
After `minikube start` the port-forward must be restarted (step 8).
To go back to Compose later: `minikube stop`, then `docker-compose up -d`.

## What this proves
- Deployments, Services, ConfigMap, Secret, StatefulSet + PersistentVolumeClaims
- A Job for database migrations
- Ingress path routing to five services behind one address
- Scaling and self-healing
