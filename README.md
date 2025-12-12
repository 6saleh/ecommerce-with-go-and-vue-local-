# Ecommerce (Go + Postgres + Vue + Tailwind + Docker)

Local development via Docker Compose. See Makefile for commands.

- API: http://localhost:8080/api/healthz
- Web (Vite dev): http://localhost:5173/
- MailHog: http://localhost:8025/
- MinIO: http://localhost:9001/ (console), API: http://localhost:9000/

Create `.env` from `.env.example` if you want to override defaults.

```bash
make up
```

