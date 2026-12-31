# Tasks Service — Windows Setup & Test Guide

Adds projects and tasks, scoped to an org. Reuses the same JWT pattern as
auth/orgs — no new login flow needed.

## 1. Generate go.sum locally (required before Docker will build it)

```powershell
cd C:\Users\Hp\Downloads\nexus\services\tasks
go mod tidy
```

## 2. Rebuild everything with Compose

From the project root:

```powershell
cd C:\Users\Hp\Downloads\nexus
docker-compose up --build
```

This now also applies the tasks migration automatically (projects + tasks
tables) and starts `tasks-service` on host port **8083**.

Watch for:
```
nexus-migrate | Applying tasks migrations...
nexus-migrate | CREATE TABLE
nexus-migrate | CREATE TABLE
nexus-tasks   | tasks service listening on :8080
```

## 3. Test it (new terminal)

**Get a token and your org ID** (reuse Alice from before, or register fresh
since Compose gives you a clean database each time you ran `-v`):

```powershell
$reg = Invoke-RestMethod -Uri "http://localhost:8081/api/auth/register" -Method Post -ContentType "application/json" -Body (@{ email = "a@b.com"; password = "password123"; display_name = "Alice" } | ConvertTo-Json)
$headers = @{ Authorization = "Bearer $($reg.access_token)" }

$org = Invoke-RestMethod -Uri "http://localhost:8082/api/orgs" -Method Post -Headers $headers -Body (@{ name = "Acme Inc"; slug = "acme" } | ConvertTo-Json) -ContentType "application/json"
$orgId = $org.id
$orgId
```

**Create a project:**

```powershell
$project = Invoke-RestMethod -Uri "http://localhost:8083/api/tasks/projects" -Method Post -Headers $headers -Body (@{ org_id = $orgId; name = "Website Redesign"; description = "Q4 marketing site refresh" } | ConvertTo-Json) -ContentType "application/json"
$project
$projectId = $project.id
```

**List projects in the org:**

```powershell
Invoke-RestMethod -Uri "http://localhost:8083/api/tasks/projects?org_id=$orgId" -Method Get -Headers $headers
```

**Create a task in the project:**

```powershell
$task = Invoke-RestMethod -Uri "http://localhost:8083/api/tasks/projects/$projectId/tasks" -Method Post -Headers $headers -Body (@{ title = "Design homepage mockup"; description = "Figma draft for review" } | ConvertTo-Json) -ContentType "application/json"
$task
$taskId = $task.id
```

**List tasks in the project:**

```powershell
Invoke-RestMethod -Uri "http://localhost:8083/api/tasks/projects/$projectId/tasks" -Method Get -Headers $headers
```

**Update the task (move it to in_progress):**

```powershell
Invoke-RestMethod -Uri "http://localhost:8083/api/tasks/$taskId" -Method Patch -Headers $headers -Body (@{ status = "in_progress" } | ConvertTo-Json) -ContentType "application/json"
```

**Get a single task:**

```powershell
Invoke-RestMethod -Uri "http://localhost:8083/api/tasks/$taskId" -Method Get -Headers $headers
```

**Delete the task:**

```powershell
Invoke-RestMethod -Uri "http://localhost:8083/api/tasks/$taskId" -Method Delete -Headers $headers
```

## What this proves
- Multi-service data ownership (tasks/projects reference orgs owned by a
  different service's tables, same database)
- Role enforcement resolved dynamically (project/task → org_id → role
  lookup, since org_id isn't in the URL for most task routes)
- Partial updates via SQL `COALESCE` (PATCH only touches fields you send)

## Next
- OAuth (Google/GitHub login) to finish out the auth service
- RAG service — this is the point where your stack starts looking like the
  full "Nexus" platform
