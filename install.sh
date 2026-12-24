#!/bin/sh
# Installs the panel, or updates it when it is already installed.
set -eu

# Everything is in a function, so `git pull` can safely replace this file while it runs.
main() {
  cd "$(dirname "$0")"
  dir=$(pwd)
  export PWD="$dir" # docker-compose.yml passes it to the panel
  if [ "$(id -u)" != 0 ]; then
    echo "Uruchom jako root: sudo ./install.sh" >&2
    exit 1
  fi
  if ! docker compose version >/dev/null 2>&1; then
    echo "Brak Dockera. Zainstaluj go poleceniem: curl -fsSL https://get.docker.com | sh" >&2
    exit 1
  fi

  echo "Pobieram najnowszą wersję…"
  # The checkout may belong to another user, which git refuses by default.
  git -c safe.directory="$dir" pull --ff-only

  echo "Buduję panel (kilka minut)…"
  docker build -t vps-panel --build-arg VERSION="$(git -c safe.directory="$dir" rev-parse --short=12 HEAD)" .

  if [ ! -f .env ]; then
    docker run --rm -it -v "$dir:/out" vps-panel setup /out/.env
    printf 'Domena panelu, np. panel.mojadomena.pl (Enter, jeśli jej nie masz): '
    read -r domain
    case $domain in
      *[!A-Za-z0-9.-]*) echo "Pomijam nieprawidłową domenę. Wpisz ją ręcznie do .env jako DOMAIN=" >&2 ;;
      *) sed -i "s/^DOMAIN=.*/DOMAIN=$domain/" .env ;;
    esac
  fi

  domain=$(sed -n 's/^DOMAIN=//p' .env)
  if [ -n "$domain" ]; then
    docker compose --profile https up -d
    echo "Gotowe: https://$domain (login: admin)"
  else
    docker compose up -d
    echo "Gotowe. Panel działa na 127.0.0.1:8080 (login: admin). Dostęp przez tunel SSH opisuje README.md."
  fi
}

main
exit
