# MateBot Runner

Lekki, jednoplikowy klient w Go, który zamienia Twój komputer, Maca albo serwer
w **nod MateBota**. Runner odbiera zadania z kolejki REST (wychodzący HTTPS),
uruchamia lokalne silniki AI i odsyła wynik. Bez WebSocketów, bez stałego
procesu po stronie hostingu i bez instalowania Composera.

Lightweight Go client that turns your computer into a **MateBot node**. It pulls
jobs over outgoing HTTPS REST, runs local AI engines and posts the result back.

## Funkcje / Features

- **Silniki:** `opencode`, `kilo`, `agy` oraz `openrouter` (HTTPS API).
- **Zero zależności:** wyłącznie biblioteka standardowa Go, `CGO_ENABLED=0`.
- **5 platform:** macOS arm64/amd64, Linux amd64/arm64, Windows amd64.
- **Config 0600:** token `mbnode_...` trafia tylko do `~/.matebot-runner/config.json`.
- **Praca w tle:** `launchd` (macOS), `systemd --user` (Linux), Task Scheduler (Windows).
- **Diagnostyka:** `doctor` pokazuje OS, silniki, modele, config i test huba.
- **Adaptacyjny polling:** respektuje `next_poll_ms`, backoff 2–30 s, czyste wyjście na 401.
- **Timeout zadania:** domyślnie 180 s, konfigurowalny (`--timeout` lub `task_timeout_sec` w configu).

## Instalacja / Install

### macOS i Linux

```sh
curl -fsSL https://raw.githubusercontent.com/MatSzyDev/matebot-runner/main/install.sh | sh
```

Z parowaniem od razu:

```sh
curl -fsSL https://raw.githubusercontent.com/MatSzyDev/matebot-runner/main/install.sh \
  | sh -s -- --url https://bot.matebot.eu --token mbnode_TWOJ_TOKEN
```

### Windows (PowerShell)

```powershell
irm https://raw.githubusercontent.com/MatSzyDev/matebot-runner/main/install.ps1 | iex
```

Albo z parametrami:

```powershell
.\install.ps1 -Url https://bot.matebot.eu -Token mbnode_TWOJ_TOKEN
```

Ręcznie: pobierz archiwum z [GitHub Releases](https://github.com/MatSzyDev/matebot-runner/releases),
sprawdź `checksums.txt` i połóż binarkę w `PATH`.

## Parowanie / Pairing

1. W panelu MateBot otwórz **Nody**, dodaj node i skopiuj token `mbnode_...`.
2. Uruchom:

```sh
matebot-runner init --url https://bot.matebot.eu --token mbnode_... --name "MacBook"
matebot-runner start
```

3. Autostart w tle:

```sh
matebot-runner service install
matebot-runner service status
```

Token jest pokazywany w panelu tylko raz. Runner zapisuje go lokalnie z prawami
`0600` i nigdy nie wysyła go nigdzie poza nagłówkiem `Authorization` do huba.

## Komendy / Commands

```text
matebot-runner init --url ... --token ... [--name ...] [--workdir ...] [--timeout SEKUNDY]
matebot-runner start [--once] [--config PATH] [--url ...] [--token ...] [--timeout SEKUNDY]
matebot-runner doctor [--config PATH]
matebot-runner service install|uninstall|status
matebot-runner version
```

`--once` wykonuje jeden cykl pollingu i kończy pracę — wygodne do testów.

### Zmiana limitu czasu zadania (timeout)

Domyślny limit na jedno zadanie to **180 s** (3 minuty). Serwer MateBot nie przerywa dłuższych zadań, bo runner co 15 s wysyła sygnał postępu (`/chunk`), przedłużając rezerwację (lease) o kolejne 120 s. Limit możesz zwiększyć na dwa sposoby:

- **Flagą CLI** (np. 15 minut = `900` s, 30 minut = `1800` s):
  ```sh
  matebot-runner init --url https://bot.matebot.eu --token mbnode_... --timeout 900
  # albo jednorazowo przy starcie:
  matebot-runner start --timeout 900
  ```
- **W pliku `~/.matebot-runner/config.json`** (pole `"task_timeout_sec": 900`, potem zrestartuj usługę w tle).

Uwaga: wartość `0` wraca do domyślnych `180` s — podaj konkretną liczbę sekund (np. `900`, `1800`, `3600`).

### ENV

```text
MATEBOT_HUB_URL, MATEBOT_NODE_TOKEN, MATEBOT_NODE_NAME,
MATEBOT_WORKDIR, OPENROUTER_API_KEY
```

Kolejność: plik config → ENV → flagi CLI.

## Protokół / Protocol

```text
POST /api/runner/poll                       heartbeat + pobranie zadania
POST /api/runner/tasks/{id}/chunk           postęp i przedłużenie lease
POST /api/runner/tasks/{id}/complete        wynik końcowy
Authorization: Bearer mbnode_...
```

`poll` wysyła hostname, OS, listę silników z modelami i telemetrię
(CPU/RAM/dysk/uptime, jeśli dostępne). Hub odpowiada `task` albo `null` oraz
`next_poll_ms`.

## Silniki / Engines

| Silnik | Wywołanie |
| --- | --- |
| `opencode` | `opencode run [--model MODEL] PROMPT` |
| `kilo` | `kilo run --format json --model MODEL --auto PROMPT` (parser JSONL) |
| `agy` | `agy --print=PROMPT --output-format=text --print-timeout=180` |
| `openrouter` | `POST https://openrouter.ai/api/v1/chat/completions` |

Prompt składa się z instrukcji agenta, ostatnich 10 wiadomości i nowego
polecenia. `fallback_model` jest próbowany, gdy główny model zawiedzie.
`workdir` z zadania jest używany tylko, jeśli istnieje i nie zawiera `..`;
inaczej runner wraca do katalogu z konfiguracji.

## Rozwój / Development

```sh
go vet ./...
go test ./...
go test -race ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./cmd/matebot-runner
```

CI: GitHub Actions (Linux `vet` + `test -race`, macOS i Windows `test`).
Release: tag `v*` buduje 5 archiwów, `checksums.txt` i publikuje GitHub Release.

## Bezpieczeństwo / Security

- Token w configu ma prawa `0600`, katalog `0700`.
- Runner nie loguje tokenu ani pełnych sekretów.
- 401 oznacza odwołany node: runner kończy pracę z kodem 1.
- Limity: zadanie 180 s (domyślnie; konfigurowalne przez `--timeout` lub `task_timeout_sec` w `~/.matebot-runner/config.json`), poll 45 s, backoff maks. 30 s.

## Licencja / License

MIT — see [LICENSE](LICENSE).
