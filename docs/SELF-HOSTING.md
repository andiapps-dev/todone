# Self-hosting ToDone

ToDone runs as two containers, the app and Postgres, started with one command.

## Quick start

```sh
git clone https://github.com/andiapps-dev/todone && cd todone
./setup.sh                 # writes .env with a random database password
docker compose up -d
docker compose logs app    # prints a one-time SETUP link
```

Open the link, choose the admin password, and you are in. It works at <http://localhost:8110> straight away. Set
`ADMIN_PASSWORD` in `.env` before the first start to skip the link.

Add people on **People & use** (account menu): each gets a one-time link to choose a password. The same button resets
a forgotten password. `ALLOW_SIGNUP=true` lets anyone who can reach the page make an account instead; people can then only find each other to share a list by typing a whole username.

## HTTPS and a reverse proxy

Phones only install the app and receive reminders over HTTPS (`localhost` is the one exception). Put any reverse proxy
in front of port 8110, then in `.env` set `BASE_URL=https://todone.example.org` and `TRUST_PROXY=true`
(`./setup.sh https://todone.example.org` does both on a new install), and `docker compose up -d` again.

The proxy must pass the original `Host` and add `X-Forwarded-For`; ToDone uses the last address in that header only to
slow down password guessing. Long-lived connections (`/api/events`) must not be buffered.

Caddy (certificates are automatic):

```
todone.example.org {
	reverse_proxy 127.0.0.1:8110
}
```

nginx:

```
location / {
	proxy_pass http://127.0.0.1:8110;
	proxy_set_header Host $host;
	proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
	proxy_buffering off;
}
```

Traefik: route the host to the `app` service on port 8110; it sets `X-Forwarded-For` itself.

If the proxy is on another machine, set `BIND=0.0.0.0` so the port is reachable from it, and keep it off the internet.

## Settings

All are in `.env` (see `.env.example`): `POSTGRES_PASSWORD`, `BASE_URL`, `ADMIN_USER`, `ADMIN_PASSWORD`, `ALLOW_SIGNUP`,
`BIND`, `PORT`, `TZ`, `TRUST_PROXY`, `TODONE_VERSION`. Push reminders need no setup: the server makes its own keys
on first start and keeps them in the database (never change them: every phone's subscription is tied to them).

## Backup and restore

Everything is in the database.

```sh
docker compose exec db pg_dump -U todone todone > todone-$(date +%F).sql
# restore into an empty install:
docker compose exec -T db psql -U todone todone < todone-2026-12-20.sql
```

## Upgrading

```sh
docker compose pull && docker compose up -d
```

Database changes are applied automatically at start. Read CHANGELOG.md first, and take a backup. To stay on a release,
set `TODONE_VERSION` in `.env`.
