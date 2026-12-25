# Panel VPS

Panel do zarządzania serwerem: zasoby na żywo, kontenery Docker, serwery gier z kopiami zapasowymi, usługi systemowe, pakiety `apt` i terminal.
Działa jako strona www oraz aplikacja na komputer i Androida. Aplikacje łączą się z tym samym serwerem.

> Kto zna hasło do panelu, ma na serwerze uprawnienia roota. Użyj długiego hasła i wystawiaj panel tylko przez HTTPS lub tunel SSH.

## Spis treści

1. [Instalacja na serwerze](#1-instalacja-na-serwerze)
2. [Dostęp do panelu](#2-dostęp-do-panelu)
3. [Aplikacja na komputer](#3-aplikacja-na-komputer)
4. [Aplikacja na Androida](#4-aplikacja-na-androida)
5. [Aktualizacja, zmiana hasła, usunięcie](#5-aktualizacja-zmiana-hasła-usunięcie)
6. [Serwery gier](#6-serwery-gier)
7. [Gdy coś nie działa](#7-gdy-coś-nie-działa)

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

**Krok 3.** Pobierz panel i uruchom instalator (kilka minut):

```sh
git clone https://github.com/BMW0807/Panel_VPS.git /opt/panel-vps
cd /opt/panel-vps
./install.sh
```

Instalator zapyta o hasło administratora (min. 12 znaków, wpisywany tekst jest niewidoczny) i o domenę. Jeśli nie masz domeny, naciśnij Enter.

## 2. Dostęp do panelu

Panel nasłuchuje tylko lokalnie, na `127.0.0.1:8080`, więc nie widać go z internetu, dopóki nie wybierzesz jednej z opcji. Login to `admin`.

### Opcja A: własna domena z automatycznym HTTPS

Wymagana, jeśli chcesz używać aplikacji na Androida.

1. U dostawcy domeny dodaj rekord `A`, np. `panel.mojadomena.pl`, wskazujący na adres IP serwera.
2. Upewnij się, że porty 80 i 443 są otwarte w zaporze i że nie używa ich inny program.
3. Podaj domenę instalatorowi. Jeśli panel już działa bez niej, dopisz ją:

```sh
sed -i 's/^DOMAIN=.*/DOMAIN=panel.mojadomena.pl/' .env
./install.sh
```

Otwórz `https://panel.mojadomena.pl`. Certyfikat pobierze się sam, zwykle w ciągu minuty.

### Opcja B: tunel SSH, bez domeny

Zostaw domenę pustą w instalatorze. Na swoim komputerze (zostaw to okno otwarte):

```sh
ssh -L 8080:127.0.0.1:8080 uzytkownik@adres-serwera
```

Otwórz <http://localhost:8080>.

### Opcja C: masz już nginx, Caddy lub inne proxy

Zostaw domenę pustą w instalatorze i przekieruj swoją na `127.0.0.1:8080`. Proxy musi przepuszczać WebSockety i ustawiać `X-Forwarded-For`. Przykład dla nginx (wewnątrz bloku `server` z HTTPS):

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

### Logowanie dwuetapowe

Panel daje pełną władzę nad serwerem, więc włącz je od razu: **Serwer → Logowanie dwuetapowe → Włącz**. Zeskanuj kod w Proton Authenticator, Aegis, Google Authenticator lub podobnej aplikacji i przepisz 6 cyfr. Na tym samym telefonie zamiast skanować wpisz pokazany klucz.

**Zgubiony telefon?** Zaloguj się na serwer przez SSH i wyłącz drugi etap:

```sh
rm /etc/vps-panel/auth.json
cd /opt/panel-vps && docker compose restart panel
```

Próby logowania, także nieudane, z adresami IP pokazuje `docker compose logs panel`.

## 3. Aplikacja na komputer

Najpierw zainstaluj panel na serwerze. Przy logowaniu w aplikacji podaj adres panelu, np. `panel.mojadomena.pl`, a przy tunelu SSH `http://localhost:8080`.

**Gotowe instalatory** są na stronie [Releases](https://github.com/BMW0807/Panel_VPS/releases/latest): `.exe` (Windows), `.dmg` (macOS z procesorem Apple), `.deb`, `.rpm` lub `.AppImage` (Linux) i `.pkg.tar.zst` (CachyOS, Arch: `sudo pacman -U plik`).

**Aktualizacja.** Aplikacja sama sprawdza, czy jest nowsza wersja, i pokazuje o tym pasek. Kliknij **Serwer → Zaktualizuj aplikację**. Plik pobiera się przez Twój panel, a aplikacja instaluje go tylko z prawidłowym podpisem. Linux poprosi o hasło administratora (poza AppImage). Działa od wersji 0.6.0, starszą zaktualizuj raz ręcznie.

Instalatory nie są podpisane, więc Windows i macOS ostrzegą przy pierwszym uruchomieniu.

**CachyOS i Arch Linux, własny pakiet.** Buduje się z pobranego repozytorium i pojawia w menu aplikacji:

```sh
cd packaging/arch
makepkg -si
```

Aktualizacja: `git pull` i ponownie `makepkg -si`. Usunięcie: `sudo pacman -R panel-vps`.

**Linux, własna kompilacja.** Potrzebne są Node.js, Rust i [zależności Tauri](https://tauri.app/start/prerequisites/):

```sh
cd frontend
npm ci
npx tauri build --no-bundle
./src-tauri/target/release/vps-panel
```

## 4. Aplikacja na Androida

Aplikacja łączy się tylko przez HTTPS, więc panel musi mieć domenę (opcja A lub C).

Gotowy plik `-android.apk` jest na stronie [Releases](https://github.com/BMW0807/Panel_VPS/releases/latest). Późniejsze wersje zainstalujesz przyciskiem **Serwer → Zaktualizuj aplikację**; za pierwszym razem Android poprosi o zgodę na instalowanie aplikacji z tego źródła. Własna kompilacja ma inny podpis, więc nie zaktualizuje się z Releases.

Poniżej opis własnej kompilacji.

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

**Aktualizacja z panelu:** zakładka **Serwer**, przycisk **Zaktualizuj panel**. Kontenery i gry działają w tym czasie dalej.

**Aktualizacja przez SSH** (konieczna za pierwszym razem, jeśli masz wersję bez zakładki Serwer):

```sh
cd /opt/panel-vps
git pull
./install.sh
```

Hasło i ustawienia zostają. Aplikacje na komputer i telefon aktualizujesz osobno, instalując nową wersję na starej.

**Zmiana hasła** (wylogowuje wszystkie urządzenia, instalator zapyta ponownie o hasło i domenę):

```sh
cd /opt/panel-vps
mv .env .env.stary
./install.sh
rm .env.stary
```

**Usunięcie panelu:**

```sh
docker compose --profile https down
```

## 6. Serwery gier

Minecraft ma własną zakładkę **Minecraft**, pozostałe gry są w zakładce **Gry**. Wybierz grę, ustaw ją i kliknij **Utwórz serwer**. Pierwszy start trwa kilka minut, bo gra dopiero się pobiera; postęp widać w **Logach**.

| Gra | Pamięć | Porty do otwarcia w zaporze dostawcy VPS |
|---|---|---|
| Minecraft Java | od 2 GB | 25565 TCP |
| Minecraft Bedrock | od 1 GB | 19132 TCP, 19140-19155 UDP |
| Valheim | od 4 GB | 2456-2457 UDP |
| Terraria | od 1 GB | 7777 TCP |
| Factorio | od 2 GB | 34197 UDP |
| Palworld | od 16 GB | 8211 UDP |

- **Konsola** pokazuje grę na żywo i przyjmuje polecenia, np. `op TwojNick` w Minecrafcie. W Valheim i Palworld otwiera powłokę kontenera.
- **Mody** instalują dodatki, patrz niżej.
- **Aktualizacja gry:** gdy gra zgłasza inną wersję serwera, zrób kopię, zatrzymaj serwer, usuń go i utwórz pod tą samą nazwą. Panel pobierze najnowszą wersję, a świat zostanie.
- **Kopia** zatrzymuje serwer na chwilę i zapisuje świat w `/var/backups/vps-panel`. **Przywróć** zastępuje nią obecny świat.
- Usunięcie serwera nie kasuje świata. Wróci, gdy utworzysz tę samą grę pod tą samą nazwą. Aby skasować go na stałe, użyj w terminalu `docker volume ls` i `docker volume rm`.
- Docker sam otwiera porty na serwerze i omija przy tym `ufw`.
- Inną grę uruchomisz przez **Kontenery → Nowy kontener**, jeśli ma obraz Dockera.

### Mody i wtyczki

| Gra | Co zrobić |
|---|---|
| Minecraft Java | Zakładka **Minecraft → Wtyczki i mody**: wybierz z katalogu [Modrinth](https://modrinth.com) albo wgraj własny plik `.jar`. Panel dobiera wersję i wymagane dodatki. Serwer musi mieć rodzaj Paper (wtyczki) albo Fabric, Forge lub NeoForge (mody). |
| Factorio | **Mody → Wgraj plik**, archiwum `.zip` z [mods.factorio.com](https://mods.factorio.com) |
| Valheim | Utwórz serwer z włączoną opcją **Mody (BepInEx)**, potem wgraj `.dll` lub `.zip` z [Thunderstore](https://thunderstore.io/c/valheim/) |

- Po każdej zmianie zrestartuj serwer. Przed większą zrób **Kopię**.
- Zwykły serwer Minecrafta zmienisz przyciskiem **Zmień na Paper**. Panel zrobi kopię świata i zachowa wersję gry. Dla najnowszych wersji Minecrafta Paper bywa jeszcze wydaniem testowym.
- Powrót z Paper: usuń serwer, utwórz pod tą samą nazwą z rodzajem Zwykły i tą samą wersją, a potem przywróć kopię sprzed zmiany.
- Nie uruchamiaj istniejącego świata w starszej wersji gry, bo to go uszkodzi.
- Mody Fabric, Forge i NeoForge gracze zwykle muszą mieć także u siebie. Wtyczek Paper nie muszą.
- Przy modach wpisz konkretną wersję gry zamiast `LATEST`, bo po aktualizacji Minecrafta mody mogą przestać działać.

## 7. Gdy coś nie działa

| Objaw | Co zrobić |
|---|---|
| Strona się nie otwiera | `docker compose --profile https ps` pokaże, czy kontenery działają, a `docker compose logs panel` pokaże błędy |
| Błąd certyfikatu | `docker compose --profile https logs caddy`; sprawdź, czy domena wskazuje na serwer i czy porty 80 i 443 są otwarte |
| `address already in use` | inny program zajmuje port. Dla 80 i 443 użyj opcji C. Przy 8080 zmień `ADDR` w `.env`; w opcji A zmień też port w `docker-compose.yml` |
| `dubious ownership` przy aktualizacji | katalog panelu musi należeć do roota: `chown -R root:root /opt/panel-vps` |
| Kod dwuetapowy jest odrzucany | sprawdź godzinę w telefonie i na serwerze (`timedatectl`). Każdy kod działa raz |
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

### Wydanie nowej wersji aplikacji

1. Podnieś wersję w `package.json`, `package-lock.json`, `tauri.conf.json`, `Cargo.toml`, `Cargo.lock` i `PKGBUILD`, wypchnij zmiany.
2. Uruchom **Actions → Aplikacja na komputer** i zbuduj lokalnie APK oraz pakiet pacmana do `release/`.
3. `./release.sh <numer zadania>` podpisze pliki i opublikuje wydanie.

Klucze `release/updater.key` i `release/android.keystore` istnieją tylko na Twoim komputerze. Zrób ich kopię w bezpiecznym miejscu: bez nich zainstalowane aplikacje nie przyjmą już aktualizacji.

## Budowa

```
backend/            Go: REST, WebSockety, jeden plik na moduł
  auth.go           logowanie, JWT, limit prób, `setup`
  state.go          logowanie dwuetapowe, wylogowanie urządzeń
  metrics.go        procesor, RAM, dyski, sieć
  docker.go         Docker Engine API przez socket
  create.go         tworzenie kontenerów
  backup.go         kopie zapasowe gier
  mods.go           mody i wtyczki (Modrinth, wgrywanie)
  paper.go          zmiana serwera Minecrafta na Paper
  command.go        polecenia do konsoli gry
  packages.go       apt
  services.go       usługi systemd
  system.go         aktualizacja panelu, obrazy, restart
  app.go            pobieranie aplikacji z GitHuba
  job.go            długie operacje, jedna naraz, z logiem
  terminal.go       powłoka hosta przez PTY
  host.go           uruchamianie poleceń na hoście (nsenter)
frontend/src/       React, Tailwind, Recharts, xterm.js
frontend/src-tauri/ powłoka Tauri 2 dla komputera i Androida
```

| Metoda | Ścieżka | Działanie |
|---|---|---|
| POST | `/api/login` | zwraca token JWT na 12 godzin |
| POST | `/api/logout`, `/api/logout/all` | kończy tę sesję lub wszystkie |
| GET, POST | `/api/2fa`, `/api/2fa/secret`, `enable`, `disable` | logowanie dwuetapowe |
| GET | `/api/containers`, `/api/containers/stats` | lista i zużycie zasobów |
| POST | `/api/containers/{id}/start`, `stop`, `restart` | akcje |
| POST | `/api/containers` | pobiera obraz, tworzy i uruchamia kontener |
| DELETE | `/api/containers/{id}` | usuwa zatrzymany kontener |
| POST | `/api/containers/{id}/backup` | kopia zapasowa serwera gry |
| POST | `/api/containers/{id}/command` | polecenie do konsoli gry |
| GET, POST | `/api/containers/{id}/mods`, `/mods/search` | lista, instalacja i wyszukiwanie modów |
| POST | `/api/containers/{id}/paper` | zmiana zwykłego serwera na Paper |
| PUT, DELETE | `/api/containers/{id}/mods/file` | wgranie i usunięcie pliku moda |
| GET, DELETE | `/api/backups`, `/api/backups/{file}` | lista i usuwanie kopii |
| POST | `/api/backups/{file}/restore` | przywraca kopię |
| GET, POST | `/api/services`, `/api/services/{unit}/{action}` | usługi systemowe |
| GET, POST | `/api/system`, `/api/system/update`, `cleanup`, `reboot` | wersja, aktualizacja, obrazy, restart |
| GET | `/api/app/{file}` | aplikacje na komputer i Androida z najnowszego wydania |
| GET | `/api/packages?q=` | zainstalowane lub wyniki wyszukiwania |
| GET | `/api/packages/{name}/removal` | co zniknie razem z pakietem |
| POST | `/api/packages/job` | start operacji `apt` |
| GET | `/api/job` | stan bieżącej długiej operacji |
| WS | `/ws/metrics`, `/ws/terminal`, `/ws/job`, `/ws/containers/{id}/logs`, `/ws/containers/{id}/console`, `/ws/services/{unit}/logs` | strumienie na żywo |

## Warto wiedzieć

- Kontener panelu jest uprzywilejowany i widzi procesy hosta. Inaczej nie mógłby instalować pakietów ani otworzyć powłoki.
- Operacje `apt` z zakładki Pakiety działają jako osobna usługa systemd, więc przetrwają restart panelu, także przy aktualizacji Dockera. Poleceń z terminala to nie dotyczy: Dockera aktualizuj w zakładce Pakiety.
- Aktualizacja z panelu pobiera i uruchamia jako root najnowszy kod z gałęzi `main`. Kto może do niej pisać, ten kontroluje serwer, więc włącz na GitHubie logowanie dwuetapowe.
- **Wyloguj** kończy sesję tego urządzenia, a **Serwer → Wyloguj wszystkie** każdego. Zmiana hasła, włączenie i wyłączenie logowania dwuetapowego też kończą pozostałe sesje.
