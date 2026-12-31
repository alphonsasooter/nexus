# Git Setup — Windows

Protects your work by saving it to GitHub. Do this once, then commit
regularly as you build.

## 1. Install Git (if not already)
https://git-scm.com/download/win — default options are fine.

## 2. Configure your identity (once, ever)

```powershell
git config --global user.name "Your Name"
git config --global user.email "you@example.com"
```

## 3. Initialize the repo

```powershell
cd C:\Users\Hp\Downloads\nexus
git init
git add .
git commit -m "Phases 1-4: auth, orgs, tasks services + Docker Compose"
```

## 4. Create a GitHub repo and push

- Go to github.com → New repository → name it `nexus` → don't initialize
  with a README (you already have one) → Create

Then:
```powershell
git remote add origin https://github.com/YOUR_USERNAME/nexus.git
git branch -M main
git push -u origin main
```

You'll be prompted to sign in — a browser window should open for GitHub
auth. If it doesn't, GitHub will show you a personal access token setup
page instead; follow its instructions.

## Going forward

Every time you finish a chunk of work:
```powershell
git add .
git status        # see what changed, sanity check before committing
git commit -m "Add tasks service"
git push
```

## Important — secrets

The `.gitignore` in this project already excludes `.env` files, so your
`JWT_SECRET` and DB passwords won't get committed **as long as you keep
them in env vars or `.env` files, not hardcoded in `docker-compose.yml`**.
Right now `docker-compose.yml` has `JWT_SECRET: change_me_dev_secret`
directly in it — that's fine for a local learning project pushed to a
**private** repo, but if you ever make this repo public, move secrets into
a `.env` file first (ask me and I'll show you how).
