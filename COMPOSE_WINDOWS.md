# Running Nexus with Docker Compose (Windows)

This replaces the "open 3 terminals and set env vars by hand" workflow.
`docker-compose up` now starts Postgres, runs both services' migrations
automatically, then starts the auth and orgs services — all in one command,
correctly wired together.

## Ports change when using Compose

Your manual setup used 9090 (auth) and 9091 (orgs). Compose uses different
host ports so it never conflicts with anything else running locally:

| Service | Compose host port |
|---|---|
| Postgres | 5432 |
| auth-service | **8081** |
| orgs-service | **8082** |

## 1. Stop your manual setup first (important — avoids port 5432 conflict)

- In each `go run main.go` terminal, press `Ctrl+C` to stop it
- Stop and remove your manually-created Postgres container (Compose creates
  its own, separate one — reusing the old one's port will conflict):

```powershell
docker stop nexus-pg
docker rm nexus-pg
```

Your old data (Alice, Bob, the Acme org) lived in that container's volume —
it won't carry over. That's expected; Compose starts a clean environment.
Re-register/re-create anything you want to test with again.

## 2. Build and start everything

From the `nexus` project root:

```powershell
cd C:\Users\Hp\Downloads\nexus
docker-compose up --build
```

First run takes a few minutes — it builds both Go images from scratch,
downloads the Postgres image, waits for Postgres to become healthy, runs
`migrate` (a one-shot container that applies every `.sql` file in both
services' `migrations` folders), then starts `auth-service` and
`orgs-service`.

You'll see interleaved logs from all containers in one terminal. Look for:
```
nexus-migrate exited with code 0
nexus-auth      | ... auth service listening on :8080
nexus-orgs      | ... orgs service listening on :8080
```
(They say `:8080` because that's the *container's internal* port — you
still reach them from Windows via 8081/8082 as mapped above.)

**Leave this terminal running** — it's now your single source of logs for
every service. Press `Ctrl+C` here to stop everything at once.

## 3. Test it (new terminal, same PowerShell patterns as before)

```powershell
$reg = Invoke-RestMethod -Uri "http://localhost:8081/api/auth/register" -Method Post -ContentType "application/json" -Body (@{ email = "a@b.com"; password = "password123"; display_name = "Alice" } | ConvertTo-Json)
$headers = @{ Authorization = "Bearer $($reg.access_token)" }

$org = Invoke-RestMethod -Uri "http://localhost:8082/api/orgs" -Method Post -Headers $headers -Body (@{ name = "Acme Inc"; slug = "acme" } | ConvertTo-Json) -ContentType "application/json"
$org
```

Same behavior as your manual runs — just one command away from a full
running stack.

## Everyday commands

```powershell
docker-compose up --build      # rebuild + start everything (after code changes)
docker-compose up              # start without rebuilding (faster, if no code changed)
docker-compose down            # stop and remove containers (keeps the Postgres volume/data)
docker-compose down -v         # stop and WIPE the database too (clean slate)
docker-compose logs -f orgs-service   # tail just one service's logs
docker-compose ps              # see what's running
```

## Next
Once you're comfortable with this, the **tasks service** gets added the same
way — a new block in `docker-compose.yml`, no manual terminal juggling
required.
