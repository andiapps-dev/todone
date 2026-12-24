# Self-hosting ToDone

ToDone runs as two containers, the app and Postgres, started with one command.

## Quick start

```sh
mkdir todone && cd todone
base=https://raw.githubusercontent.com/andiapps-dev/todone/main
curl -fsSLO $base/docker-compose.yml -O $base/.env.example -O $base/setup.sh
chmod +x setup.sh
./setup.sh                 # writes .env with random passwords and prints the admin sign-in
docker compose up -d
```

Those three files are all you need; the app itself is the published image. To pin a release, use its tag in place of
`main` in the address (for example `v1.31.5`) and set `TODONE_VERSION` in `.env` to match. To build from source instead,
`git clone https://github.com/andiapps-dev/todone`, run the same two commands inside it, and add `--build`.

Open <http://localhost:8110> and sign in as `admin` with the password `setup.sh` printed. It is also in `.env` as
`ADMIN_PASSWORD`, and is only used the first time the server starts; change it under Settings. Without `setup.sh`
(copy `.env.example` to `.env` and set `POSTGRES_PASSWORD`), leave `ADMIN_PASSWORD` empty and the server prints a
one-time link in `docker compose logs app` to choose the admin password.

Add people on **Users** (account menu): each gets a one-time link to choose a password. The same button resets
a forgotten password. There you can also change the name shown for someone, make them an admin, or block them (they are
signed out everywhere and cannot sign in until unblocked; their lists stay). `ALLOW_SIGNUP=true` lets anyone who can reach the page make an account instead; people can then only find each other to share a list by typing a whole username.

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
`BIND`, `PORT`, `TZ`, `TRUST_PROXY`, `TODONE_VERSION`. Files attached to tasks live in the `files` volume (mounted at `/data/attachments`); `ATTACHMENT_MAX_MB` (default 25, the
biggest a single file may be), `ATTACHMENT_MAX_PER_TASK` (default 5) and `ATTACHMENTS=off` (switch the feature off) are
set on the `app` service. Push reminders need no setup: the server makes its own keys
on first start and keeps them in the database (never change them: every phone's subscription is tied to them).

**Mealie (optional).** To import a recipe's ingredients from [Mealie](https://mealie.io), set `MEALIE_URL` (like `https://mealie.example.com`) and `MEALIE_TOKEN` on the `app` service, both or neither. Make the token in Mealie under a user's profile, **API Tokens**; it is read-only in use (ToDone only searches and reads recipes) and sees what that user sees, so a dedicated user is tidy. The token stays on the server, which also passes on the recipe pictures. Leave both unset and the feature does not appear.

## Signing in through an identity provider instead

The compose file runs `AUTH_MODE=local`. To let an OIDC provider (Authelia, Keycloak, Authentik and so on) decide who
signs in, set `AUTH_MODE=oidc` on the `app` service with:

| Setting | Meaning |
|---|---|
| `OIDC_ISSUER` | the provider's address (it must serve `/.well-known/openid-configuration`) |
| `OIDC_CLIENT_ID` | the client's id (default `todone`) |
| `OIDC_CLIENT_SECRET` | the client's secret |
| `ACCESS_GROUP` | people in this group may sign in (default `todone`) |
| `ADMIN_GROUP` | people in this group are administrators, and may also sign in (default `todone-admin`) |

Register `<BASE_URL>/auth/callback` as the redirect address, and make the provider send a `groups` claim; with no
groups claim nobody gets in. Group names are the provider's own, so any names work as long as these two match them.

## Backup and restore

Everything except the files attached to tasks is in the database, and the files are in the `files` volume: back up both.
A file is named by its content, so the folder can be copied while the server runs (an `rsync` or a snapshot is enough),
and a file is never changed once written.

```sh
docker compose exec db pg_dump -U todone todone > todone-$(date +%F).sql
# the attached files:
docker run --rm -v todone_files:/files -v "$PWD":/out alpine tar czf /out/todone-files-$(date +%F).tgz -C /files .
# restore into an empty install:
docker compose exec -T db psql -U todone todone < todone-2026-12-20.sql
```

Restore the files into the new `files` volume the same way (`tar xzf` instead of `czf`). A task whose file is missing
shows the file as not available; nothing else is affected. Once a day the server removes files that no task names any
more (a removed file, or a task emptied from the Trash), never one written in the last day.

## Upgrading

```sh
docker compose pull && docker compose up -d
```

Database changes are applied automatically at start. Read CHANGELOG.md first, and take a backup. To stay on a release,
set `TODONE_VERSION` in `.env`.
