param([string]$Question = "What open tasks are in the Website Redesign project, and what is our refund policy?")
$reg = Invoke-RestMethod -Uri "http://localhost:8081/api/auth/login" -Method Post -ContentType "application/json" -Body (@{ email = "a@b.com"; password = "password123" } | ConvertTo-Json)
$headers = @{ Authorization = "Bearer $($reg.access_token)" }
$orgId = (Invoke-RestMethod -Uri "http://localhost:8082/api/orgs" -Method Get -Headers $headers)[0].id
$chat = Invoke-RestMethod -Uri "http://localhost:8085/api/chat" -Method Post -Headers $headers -ContentType "application/json" -Body (@{ org_id = $orgId; question = $Question } | ConvertTo-Json)
$chat.answer