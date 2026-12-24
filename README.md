# Panel VPS

Panel do zarządzania serwerem: zasoby na żywo, kontenery Docker, pakiety `apt` i terminal.
Działa jako strona www oraz aplikacja na komputer i Androida. Aplikacje łączą się z tym samym serwerem.

> Kto zna hasło do panelu, ma na serwerze uprawnienia roota. Użyj długiego hasła i wystawiaj panel tylko przez HTTPS lub tunel SSH.

## Spis treści

1. [Instalacja na serwerze](#1-instalacja-na-serwerze)
2. [Dostęp do panelu](#2-dostęp-do-panelu)
3. [Aplikacja na komputer](#3-aplikacja-na-komputer)
4. [Aplikacja na Androida](#4-aplikacja-na-androida)
5. [Aktualizacja, zmiana hasła, usunięcie](#5-aktualizacja-zmiana-hasła-usunięcie)
6. [Gdy coś nie działa](#6-gdy-coś-nie-działa)

## 1. Instalacja na serwerze

Potrzebujesz VPS z Debianem lub Ubuntu i dostępu do niego przez SSH jako root (albo użytkownik z `sudo`).

**Krok 1.** Połącz się z serwerem i przejdź na konto root:

```sh
ssh uzytkownik@adres-serwera
sudo -i
```

**Krok 2.** Zainstaluj Git i Dockera. Jeśli `docker compose version` już działa, pomiń ostatnie polecenie:

```sh
apt update && apt install -y git curl
curl -fsSL https://get.docker.com | sh
```

**Krok 3.** Pobierz panel i zbuduj jego obraz (trwa to kilka minut):

```sh
git clone https://github.com/BMW0807/Panel_VPS.git /opt/panel-vps
cd /opt/panel-vps
docker build -t vps-panel .
```

**Krok 4.** Ustaw hasło administratora. Polecenie zapyta o nie (min. 12 znaków, wpisywany tekst jest niewidoczny) i utworzy plik `.env`:

```sh
docker run --rm -it -v "$PWD:/out" vps-panel setup /out/.env
```

Teraz wybierz sposób dostępu.

## 2. Dostęp do panelu

Panel nasłuchuje tylko lokalnie, na `127.0.0.1:8080`, więc nie widać go z internetu, dopóki nie wybierzesz jednej z opcji. Login to `admin`.

### Opcja A: własna domena z automatycznym HTTPS

Wymagana, jeśli chcesz używać aplikacji na Androida.

1. U dostawcy domeny dodaj rekord `A`, np. `panel.mojadomena.pl`, wskazujący na adres IP serwera.
2. Upewnij się, że porty 80 i 443 są otwarte w zaporze i że nie używa ich inny program.
3. Wpisz domenę do `.env` i uruchom panel:

```sh
sed -i 's/^DOMAIN=.*/DOMAIN=panel.mojadomena.pl/' .env
docker compose --profile https up -d
```

Otwórz `https://panel.mojadomena.pl`. Certyfikat pobierze się sam, zwykle w ciągu minuty.

### Opcja B: tunel SSH, bez domeny

Na serwerze:

```sh
docker compose up -d
```

Na swoim komputerze (zostaw to okno otwarte):

```sh
ssh -L 8080:127.0.0.1:8080 uzytkownik@adres-serwera
```

Otwórz <http://localhost:8080>.

### Opcja C: masz już nginx, Caddy lub inne proxy

Uruchom `docker compose up -d` i przekieruj domenę na `127.0.0.1:8080`. Proxy musi przepuszczać WebSockety i ustawiać `X-Forwarded-For`. Przykład dla nginx (wewnątrz bloku `server` z HTTPS):

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
}
```

## 3. Aplikacja na komputer

Najpierw zainstaluj panel na serwerze. Przy logowaniu w aplikacji podaj adres panelu, np. `panel.mojadomena.pl`, a przy tunelu SSH `http://localhost:8080`.

**Windows, macOS i Linux, gotowe instalatory.** Buduje je GitHub:

1. W repozytorium otwórz zakładkę **Actions**, wybierz **Aplikacja na komputer** i kliknij **Run workflow**.
2. Gdy zadanie się skończy, otwórz je i pobierz plik z sekcji **Artifacts**.
3. Rozpakuj go i uruchom instalator: `.exe` (Windows), `.dmg` (macOS), `.deb`, `.rpm` lub `.AppImage` (Linux).

Instalatory nie są podpisane, więc Windows i macOS ostrzegą przy pierwszym uruchomieniu.

**Linux, własna kompilacja.** Potrzebne są Node.js, Rust i [zależności Tauri](https://tauri.app/start/prerequisites/):

```sh
cd frontend
npm ci
npx tauri build --no-bundle
./src-tauri/target/release/vps-panel
```

## 4. Aplikacja na Androida

Aplikacja łączy się tylko przez HTTPS, więc panel musi mieć domenę (opcja A lub C).

**Krok 1.** Zbuduj APK na komputerze z Dockerem. Potrzeba ok. 10 GB wolnego miejsca:

```sh
docker build -t vps-panel-android -f Dockerfile.android .
mkdir -p release
docker run --rm -v "$PWD/release:/release" vps-panel-android
```

**Krok 2.** Prześlij `release/panel-vps.apk` na telefon (64-bitowy ARM, Android 7 lub nowszy).

**Krok 3.** Otwórz plik na telefonie, zezwól na instalację z tego źródła, a potem zaloguj się, podając domenę panelu.

Zachowaj kopię `release/android.keystore`. Bez tego klucza nowa wersja nie zainstaluje się na starej. Nie udostępniaj go nikomu i nie dodawaj do repozytorium.

## 5. Aktualizacja, zmiana hasła, usunięcie

Polecenia wykonuj na serwerze w `/opt/panel-vps`. Jeśli używasz opcji A, zawsze dodawaj `--profile https` po `docker compose`.

**Aktualizacja:**

```sh
git pull
docker build -t vps-panel .
docker compose up -d
```

**Zmiana hasła** (wylogowuje wszystkie urządzenia; w opcji A wpisz potem ponownie `DOMAIN` do `.env`):

```sh
mv .env .env.stary
docker run --rm -it -v "$PWD:/out" vps-panel setup /out/.env
docker compose up -d
rm .env.stary
```

**Usunięcie panelu:**

```sh
docker compose --profile https down
```

## 6. Gdy coś nie działa

| Objaw | Co zrobić |
|---|---|
| Strona się nie otwiera | `docker compose --profile https ps` pokaże, czy kontenery działają, a `docker compose logs panel` pokaże błędy |
| Błąd certyfikatu | `docker compose --profile https logs caddy`; sprawdź, czy domena wskazuje na serwer i czy porty 80 i 443 są otwarte |
| `address already in use` | inny program zajmuje port. Dla 80 i 443 użyj opcji C. Przy 8080 zmień `ADDR` w `.env`; w opcji A zmień też port w `docker-compose.yml` |
| „Za dużo prób logowania” | odczekaj minutę |
| Logowanie działa, ale wykresy i terminal nie | proxy nie przepuszcza WebSocketów, patrz opcja C |
| Aplikacja: „Brak połączenia z serwerem” | sprawdź adres i to, czy `CORS_ORIGINS` w `.env` zawiera wartości z `.env.example` |

## Praca nad kodem

```sh
cd backend && go run . setup ../.env               # raz
set -a; . ../.env; set +a; go run .                # API na 127.0.0.1:8080
cd frontend && npm install && npm run dev          # strona na localhost:5173
cd backend && go test ./...
```

Bez kontenera panel działa z uprawnieniami użytkownika, który go uruchomił. `apt` wymaga roota.

## Budowa

```
backend/            Go: REST, WebSockety, jeden plik na moduł
  auth.go           logowanie, JWT, limit prób, `setup`
  metrics.go        procesor, RAM, dyski, sieć
  docker.go         Docker Engine API przez socket
  packages.go       apt
  terminal.go       powłoka hosta przez PTY
  host.go           uruchamianie poleceń na hoście (nsenter)
frontend/src/       React, Tailwind, Recharts, xterm.js
frontend/src-tauri/ powłoka Tauri 2 dla komputera i Androida
```

| Metoda | Ścieżka | Działanie |
|---|---|---|
| POST | `/api/login` | zwraca token JWT na 12 godzin |
| GET | `/api/containers`, `/api/containers/stats` | lista i zużycie zasobów |
| POST | `/api/containers/{id}/start`, `stop`, `restart` | akcje |
| DELETE | `/api/containers/{id}` | usuwa zatrzymany kontener |
| GET | `/api/packages?q=` | zainstalowane lub wyniki wyszukiwania |
| GET | `/api/packages/{name}/removal` | co zniknie razem z pakietem |
| GET, POST | `/api/packages/job` | stan i start operacji `apt` |
| WS | `/ws/metrics`, `/ws/terminal`, `/ws/packages/job`, `/ws/containers/{id}/logs` | strumienie na żywo |

## Warto wiedzieć

- Kontener panelu jest uprzywilejowany i widzi procesy hosta. Inaczej nie mógłby instalować pakietów ani otworzyć powłoki.
- Operacje `apt` z zakładki Pakiety działają jako osobna usługa systemd, więc przetrwają restart panelu, także przy aktualizacji Dockera. Poleceń z terminala to nie dotyczy: Dockera aktualizuj w zakładce Pakiety.
- Wyloguj usuwa token tylko z tego urządzenia. Aby unieważnić wszystkie, zmień `JWT_SECRET` i zrestartuj panel.
