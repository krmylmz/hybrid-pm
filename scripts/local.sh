#!/bin/sh
# Run Hybrid PM on your own computer with Docker only (no Go, Node or local
# PostgreSQL needed). From the repository folder:
#
#   ./scripts/local.sh          update: switch to main, git pull, rebuild, restart the app (data is kept)
#   ./scripts/local.sh demo     same, then DELETE the database and fill it with fresh demo data
#   ./scripts/local.sh logs     follow the app's log
#   ./scripts/local.sh stop     stop the app (the database keeps running)
#
# Any command takes --port N (default 8080) to run the app on another port;
# each port is its own app container, all sharing the one database. Whatever
# container already holds the port (an older manual run, docker compose's app)
# is replaced.
#   ./scripts/local.sh --port 8081
# `demo -y` skips the question.
#
# The database runs in its own container (created on first use, data in a
# Docker volume). Settings, with their defaults:
#   HPM_DB_CONTAINER=hpm-pg  HPM_DB_PORT=5433  HPM_DB_PASSWORD=postgres
#   HPM_DB_NAME=hybrid_pm_demo  HPM_PORT=8080
#
# Everything runs inside main, which the shell parses in full before running
# it, so `git pull` rewriting this file mid-run cannot change what runs.
set -eu

say() { printf '\n==> %s\n' "$*"; }
die() { printf '\nERROR: %s\n' "$*" >&2; exit 1; }

parse_args() {
	cmd=update
	yes=no
	while [ $# -gt 0 ]; do
		case "$1" in
		--port)
			[ $# -ge 2 ] || die "--port needs a number"
			HPM_PORT=$2
			shift 2
			;;
		--port=*) HPM_PORT=${1#--port=}; shift ;;
		-y) yes=yes; shift ;;
		update | demo | logs | stop) cmd=$1; shift ;;
		*) die "unknown argument '$1' (use: update, demo, logs, stop, --port N, -y)" ;;
		esac
	done
	DB_CONTAINER=${HPM_DB_CONTAINER:-hpm-pg}
	DB_PORT=${HPM_DB_PORT:-5433}
	DB_PASSWORD=${HPM_DB_PASSWORD:-postgres}
	DB_NAME=${HPM_DB_NAME:-hybrid_pm_demo}
	APP_PORT=${HPM_PORT:-8080}
	case "$APP_PORT" in '' | *[!0-9]*) die "--port must be a number, got '$APP_PORT'" ;; esac
	APP_CONTAINER=hpm-app-$APP_PORT
	IMAGE=hybrid-pm
	SEED_IMAGE=hybrid-pm-demoseed
	# Containers reach the database through its published port on the host.
	DB_URL="postgres://postgres:${DB_PASSWORD}@host.docker.internal:${DB_PORT}/${DB_NAME}?sslmode=disable"
}

psql_db() { docker exec -i "$DB_CONTAINER" psql -v ON_ERROR_STOP=1 -q -U postgres "$@"; }

ensure_db() {
	if [ -z "$(docker ps -aq -f "name=^${DB_CONTAINER}$")" ]; then
		say "Creating database container $DB_CONTAINER (PostgreSQL 17, port $DB_PORT)"
		docker run -d --name "$DB_CONTAINER" --restart unless-stopped \
			-e POSTGRES_PASSWORD="$DB_PASSWORD" -p "127.0.0.1:${DB_PORT}:5432" \
			-v hpm-pgdata:/var/lib/postgresql/data postgres:17 >/dev/null
	elif [ -z "$(docker ps -q -f "name=^${DB_CONTAINER}$")" ]; then
		say "Starting database container $DB_CONTAINER"
		docker start "$DB_CONTAINER" >/dev/null
	fi
	i=0
	until docker exec "$DB_CONTAINER" pg_isready -q -U postgres 2>/dev/null; do
		i=$((i + 1))
		[ "$i" -lt 60 ] || die "the database in $DB_CONTAINER did not start"
		sleep 1
	done
	if [ "$(psql_db -tAc "select 1 from pg_database where datname = '$DB_NAME'")" != "1" ]; then
		say "Creating database $DB_NAME"
		psql_db -c "create database \"$DB_NAME\""
	fi
}

stop_app() {
	# Our container for this port, and any other container holding the port
	# (e.g. an older `docker run` started by hand).
	ids=$( (docker ps -aq -f "name=^${APP_CONTAINER}$"; docker ps -q -f "publish=$APP_PORT") | sort -u)
	if [ -n "$ids" ]; then
		# shellcheck disable=SC2086
		say "Replacing what runs on port $APP_PORT: $(docker inspect -f '{{.Name}}' $ids | tr -d / | tr '\n' ' ')"
		# shellcheck disable=SC2086
		docker rm -f $ids >/dev/null
	fi
}

start_app() {
	say "Starting the app on port $APP_PORT"
	docker run -d --name "$APP_CONTAINER" --restart unless-stopped -p "127.0.0.1:${APP_PORT}:8080" \
		-e APP_ENV=dev -e SECURE_COOKIES=false -e DATABASE_URL="$DB_URL" "$IMAGE" >/dev/null
	i=0
	until curl -fs "http://localhost:${APP_PORT}/readyz" >/dev/null 2>&1; do
		i=$((i + 1))
		if [ "$i" -ge 60 ]; then
			docker logs --tail 30 "$APP_CONTAINER" >&2 || true
			die "the app did not become ready (log above)"
		fi
		sleep 1
	done
}

update_code() {
	branch=$(git rev-parse --abbrev-ref HEAD)
	if [ "$branch" != main ]; then
		say "Switching from branch $branch to main"
		git checkout main || die "could not switch to main (uncommitted changes?). Run: git stash && git checkout main"
	fi
	say "Updating the code (git pull)"
	git pull --ff-only origin main || die "git pull failed (local commits on main?). Run: git status"
	say "Building the app image (the first time takes a few minutes)"
	commit=$(git rev-parse --short HEAD)
	docker build --build-arg VERSION=local --build-arg COMMIT="$commit" -t "$IMAGE" .
}

reset_demo() {
	say "Building the demo seeder"
	docker build --target demoseed -t "$SEED_IMAGE" .
	say "Deleting database $DB_NAME and filling it with demo data"
	psql_db -c "drop database if exists \"$DB_NAME\" with (force)" -c "create database \"$DB_NAME\""
	docker run --rm -e DATABASE_URL="$DB_URL" "$SEED_IMAGE"
}

main() {
	parse_args "$@"
	cd "$(dirname "$0")/.."
	docker info >/dev/null 2>&1 || die "Docker is not running. Start Docker Desktop and try again."

	case "$cmd" in
	logs) exec docker logs -f "$APP_CONTAINER" ;;
	stop)
		stop_app
		return 0
		;;
	demo)
		if [ "$yes" != yes ]; then
			printf 'This DELETES everything in database "%s" and loads fresh demo data. Continue? [y/N] ' "$DB_NAME"
			read -r answer
			case "$answer" in y | Y | yes | e | E | evet) ;; *) die "cancelled" ;; esac
		fi
		;;
	esac

	update_code
	ensure_db
	stop_app
	if [ "$cmd" = demo ]; then
		reset_demo
	fi
	start_app

	say "Ready: http://localhost:${APP_PORT}  (code $(git log -1 --format='%h %s' | cut -c1-70))"
	echo "    Check the running build: http://localhost:${APP_PORT}/api/v1/version"
	echo "    Already open tabs: reload them (Cmd+Shift+R) to get the new screens."
	if [ "$cmd" = demo ]; then
		echo "    Organization: demo   User: admin   Password: Demo.2026!"
	fi
}

main "$@"
exit
