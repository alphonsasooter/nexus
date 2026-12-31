# Orgs Service — Windows Setup & Test Guide

This service shares the same Postgres database as the auth service, so keep
`nexus-pg` running and keep the auth service on its port (9090 in your setup)
so you can generate real JWTs to test with.

## 1. Run the extra migration (adds org_invites table)

From the `nexus` project root:

```powershell
Get-Content .\services\orgs\migrations\0002_org_invites.sql | docker exec -i nexus-pg psql -U nexus -d nexus
```

## 2. Install dependencies

```powershell
cd C:\Users\Hp\Downloads\nexus\services\orgs
go mod tidy
```

## 3. Run the service (use a different port than auth — e.g. 9091)

```powershell
$env:DATABASE_URL = "postgres://nexus:nexus_dev_pw@localhost:5432/nexus?sslmode=disable"
$env:JWT_SECRET = "dev_secret"
$env:PORT = "9091"
go run main.go
```

**Important:** `JWT_SECRET` must be the exact same value you used for the auth
service, since orgs verifies tokens the auth service issued — it doesn't
create its own.

Wait for:
```
connected to database
orgs service listening on :9091
```

## 4. Get a fresh token from your auth service

In a new terminal (auth service still running on 9090):

```powershell
curl.exe -X POST localhost:9090/api/auth/login -H "Content-Type: application/json" -d '{\"email\":\"a@b.com\",\"password\":\"password123\"}'
```

Copy the `access_token` value from the response for the steps below.

## 5. Test the orgs service

**Create an org** (you become admin automatically):

```powershell
curl.exe -X POST localhost:9091/api/orgs -H "Authorization: Bearer PASTE_TOKEN" -H "Content-Type: application/json" -d '{\"name\":\"Acme Inc\",\"slug\":\"acme\"}'
```

Copy the `id` from the response — that's your `ORG_ID` for the next calls.

**List your orgs:**

```powershell
curl.exe localhost:9091/api/orgs -H "Authorization: Bearer PASTE_TOKEN"
```

**Get one org's details:**

```powershell
curl.exe localhost:9091/api/orgs/PASTE_ORG_ID -H "Authorization: Bearer PASTE_TOKEN"
```

**List members (should show just you, as admin):**

```powershell
curl.exe localhost:9091/api/orgs/PASTE_ORG_ID/members -H "Authorization: Bearer PASTE_TOKEN"
```

**Invite a second person** (register a second user first via the auth
service with a different email, e.g. `b@c.com`, then invite that email):

```powershell
curl.exe -X POST localhost:9091/api/orgs/PASTE_ORG_ID/invite -H "Authorization: Bearer PASTE_TOKEN" -H "Content-Type: application/json" -d '{\"email\":\"b@c.com\",\"role\":\"member\"}'
```

This returns an `invite_token` (in a real app it'd be emailed as a link).

**Accept the invite** — log in as the invited user (`b@c.com`) to get *their*
access token, then:

```powershell
curl.exe -X POST localhost:9091/api/orgs/invite/accept -H "Authorization: Bearer PASTE_B_TOKEN" -H "Content-Type: application/json" -d '{\"token\":\"PASTE_INVITE_TOKEN\"}'
```

**Change a member's role** (as admin):

```powershell
curl.exe -X PATCH localhost:9091/api/orgs/PASTE_ORG_ID/members/PASTE_B_USER_ID/role -H "Authorization: Bearer PASTE_TOKEN" -H "Content-Type: application/json" -d '{\"role\":\"admin\"}'
```

**Remove a member** (as admin):

```powershell
curl.exe -X DELETE localhost:9091/api/orgs/PASTE_ORG_ID/members/PASTE_B_USER_ID -H "Authorization: Bearer PASTE_TOKEN"
```

---

## What this proves

- Cross-service JWT verification (orgs trusts tokens it didn't issue)
- Role-based access control (admin/member/viewer) enforced per-route
- Multi-tenant data modeling (org_members join table)
- Transactional writes (org creation, invite acceptance both use DB transactions)
- Invite-by-email flow with token expiry

## Next
- Run both services together via `docker-compose up --build` from the project root
- Then: **tasks service** (projects/tasks CRUD, scoped to org_id)
