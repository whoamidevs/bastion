<p align="center">
  <img src="docs/images/banner.svg" alt="Bastion — SSH через Tor и защита серверов без риска потерять доступ" width="100%">
</p>

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white">
  <img alt="Svelte" src="https://img.shields.io/badge/Svelte-5-FF3E00?style=flat-square&logo=svelte&logoColor=white">
  <img alt="Wails" src="https://img.shields.io/badge/Wails-v2-DF0000?style=flat-square">
  <img alt="Tor" src="https://img.shields.io/badge/Tor-SOCKS5%20%C2%B7%20.onion-7D4698?style=flat-square&logo=torproject&logoColor=white">
  <img alt="Платформы" src="https://img.shields.io/badge/macOS%20%C2%B7%20Windows%20%C2%B7%20Linux-1d2230?style=flat-square">
</p>

SSH через Tor / SOCKS5 / HTTP-прокси / jump-host и харденинг серверов **без риска залочиться**. Десктоп-приложение (Wails: Go + Svelte) с собственным дизайном, плюс CLI/TUI тем же бэкендом. Без агента на сервере.

Техническое задание: [tz-bastion.md](tz-bastion.md).

## Как это выглядит

<p align="center">
  <img src="docs/images/overview-tor.png" alt="Обзор сервера: путь подключения через три узла Tor до .onion-сервера, нагрузка и диски" width="100%">
  <br><sub>Подключение к .onion-серверу через Tor: видно каждый узел цепочки и что сервер не знает ваш настоящий адрес.</sub>
</p>

<table>
  <tr>
    <td width="50%" valign="top">
      <img src="docs/images/security.png" alt="Проверка безопасности: оценка 0–100 и список проблем по важности">
      <p align="center"><sub><b>Проверка безопасности</b>: 28 проверок, оценка 0–100 и что исправить первым</sub></p>
    </td>
    <td width="50%" valign="top">
      <img src="docs/images/playbooks.png" alt="Плейбук fail2ban с объяснением простыми словами и планом шагов">
      <p align="center"><sub><b>Плейбуки</b>: что изменится простыми словами, план на копиях файлов и автооткат</sub></p>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <img src="docs/images/stats.png" alt="Статистика: место на дисках, процессор, память, сеть и процессы">
      <p align="center"><sub><b>Статистика</b>: диски, память, сеть и самые прожорливые процессы</sub></p>
    </td>
    <td width="50%" valign="top">
      <img src="docs/images/light.png" alt="Светлая тема приложения">
      <p align="center"><sub><b>Светлая тема</b>: переключается одной кнопкой</sub></p>
    </td>
  </tr>
</table>

<sub>Скриншоты сняты на демо-серверах; IP-адреса заменены на адреса из документационных диапазонов.</sub>

## Десктоп-приложение

```
wails dev        # окно + http://localhost:34115 для отладки в браузере
wails build      # build/bin/Bastion.app (macOS), .exe / linux-бинарник на других ОС
wails build -platform windows/amd64,windows/arm64   # .exe для Windows прямо с Mac (без CGO)
```

### Windows и macOS

- **Tor.** По умолчанию `127.0.0.1:9050` (tor из brew/apt/Expert Bundle). Если там пусто, а слушает Tor Browser (`127.0.0.1:9150`), Bastion берёт его сам — на Windows это обычный способ иметь Tor.
- **ssh-agent.** macOS/Linux — `SSH_AUTH_SOCK`. Windows — служба «OpenSSH Authentication Agent» (`\\.\pipe\openssh-ssh-agent`), Pageant с OpenSSH-совместимостью, агенты 1Password/Bitwarden; `SSH_AUTH_SOCK` тоже учитывается.
- **Пароли** хранятся в связке ключей macOS / диспетчере учётных данных Windows.
- **Файлы.** При скачивании на Windows имена с `\ : * ? " < > |`, «CON», «NUL» и т.п. переименовываются (символы → `_`), имена, отличающиеся только регистром (`README` и `readme`), не затирают друг друга (так же на macOS). При загрузке с Windows права файла на сервере не копируются (Windows отдаёт 0666) — остаётся 0644 сервера.
- **Сочетания клавиш** показываются как ⌘ на macOS и Ctrl+ на Windows; заголовок окна Windows следует теме приложения.
- **CLI/TUI** собирается и под Windows (`go build ./cmd/bastion`); размер окна терминала отслеживается опросом, цвета включаются через VT-режим консоли.

Экраны: список серверов с живыми статусами и score, карточка с вкладками Обзор / Статистика / Безопасность / Сервисы / Логи / Плейбуки / Плагины (дополнительные программы для сервера со статусом «установлен»; установка и удаление идут как плейбуки) / Файлы (SFTP: просмотр, правка текстовых файлов, загрузка и скачивание, папки, переименование, удаление) / Терминал (xterm.js поверх SSH PTY) / Журнал, мастер сервера с пошаговой диагностикой, настройки с маршрутами, модальные окна для TOFU и паролей. Тёмная и светлая темы.

Панель «Как вы подключены» на обзоре показывает путь соединения: ваш реальный адрес (прямой запрос к api.ipify.org), узлы маршрута, выходной адрес Tor по данным check.torproject.org (запрос идёт через тот же Tor) и адрес, который видит сам сервер (`$SSH_CONNECTION`). Если маршрут не прямой, а сервер видит ваш реальный адрес, панель подсвечивает утечку. Во время подключения видны этапы: Tor → соединение → SSH → ключ сервера → вход. Ошибки подключения показываются человеческим языком, техническая часть — отдельной строкой. Потеря связи (сон ноутбука, смена сети, оборванная цепочка Tor) замечается по keepalive за 15–30 секунд: карточка переходит в «связь потеряна», приложение само пробует переподключиться (для серверов с кодом или паролем — один раз, затем кнопка «Подключить»).

Код: `main.go` (Wails), `internal/desktop` (биндинги и события), `frontend/` (Svelte 5 + Vite).

## CLI / TUI

```
bastion                                   # TUI
bastion add web root@203.0.113.10 --key ~/.ssh/id_ed25519
bastion add onion root@xyz.onion --route tor --password
bastion route add office socks5://user@10.0.0.5:1080,tor --password-env PROXY_PASS
bastion route test web                    # пошаговая диагностика маршрута
bastion connect web                       # терминал
bastion stats web --watch                 # статистика одним batched-вызовом
bastion check web                         # security score и findings
bastion run ssh-hardening --server web --dry-run
bastion run fail2ban --server web         # с бэкапом, watchdog и подтверждением
bastion report web                        # Markdown + JSON
bastion import-ssh-config                 # хосты из ~/.ssh/config
```

## Что реализовано (MVP)

| Область | Состояние |
|---|---|
| Транспорт: direct, SOCKS5, HTTP CONNECT, Tor, jump-host, цепочки | готово (`internal/transport`, `internal/sshx`) |
| Удалённый DNS через прокси, изоляция Tor-потоков по профилю | готово |
| Host key: strict, TOFU с подтверждением отпечатка, pinning, блокировка при смене | готово |
| Аутентификация: ключ (+passphrase), ssh-agent, пароль, keyboard-interactive (TOTP) | готово |
| Статистика одним POSIX-скриптом раз в 5 с, история для sparklines | готово (`internal/stats`) |
| Автоопределение дистрибутива / init / фаервола / fail2ban / docker / sudo | готово |
| Плейбуки YAML: идемпотентность, dry-run с **реальным diff** на staged-копиях, бэкап | готово (`internal/playbook`) |
| Guard rails: GR-1 проверочная сессия по ключу, GR-2 порт до фаервола, GR-3 whitelist по маршруту, GR-4 **серверный** watchdog (systemd-run → at → nohup), подтверждение только новой сессией | готово |
| Встроенные плейбуки: ssh-hardening, ssh-crypto, ssh-port (оба порта до подтверждения, GR-2), totp (ключ + код), firewall (ufw), fail2ban, auto-updates, updates, sysctl, sudo-user, authorized-keys-audit, swap, ntp, journald | готово (`playbooks/`) |
| Security score 0–100, 28 проверок, приоритеты «сделай это первым» | готово (`internal/security`) |
| Отчёты Markdown + JSON | готово (`internal/report`) |
| Журнал изменений (JSONL) | готово (`internal/journal`) |
| TUI: список, карточка (Обзор / Статистика / Безопасность / Сервисы / Логи / Плейбуки / Журнал), мастер, диалоги, терминал | готово (`internal/tui`, `internal/ui`) |

### Ещё не сделано

- Управляемый Tor (запуск своего `tor`, мосты obfs4/snowflake, NEWNYM): сейчас используется системный Tor на `127.0.0.1:9050`.
- Хранилище секретов (Keychain / vault): пароли спрашиваются при подключении и не сохраняются; ключи — файлы или ssh-agent.
- Уведомления, web-режим, группы «применить ко всем», PDF-отчёты, SQLite (инвентарь в YAML).
- **Не проверено на реальном Linux.** Скрипты сбора проверены синтаксически (dash) и на фикстурах Ubuntu 24.04; плейбуки — на локальном раннере и dry-run. Перед использованием на боевом сервере прогоните на тестовой ВМ (критерии приёмки — раздел 12 ТЗ).

## Как это защищает от залочивания

1. **Dry-run на копиях.** Файлы копируются в `/var/backups/bastion/stage-*`, шаги с `stage: true` исполняются на копиях, показывается `diff -u`. Сервер не меняется.
2. **Бэкап + rollback.sh** создаются до первого изменения; `rollback.sh` идемпотентен и знает про `confirmed`.
3. **Watchdog живёт на сервере.** `systemd-run --on-active=5m` (или `at`, или `nohup sleep`) ставится **до** изменений; если ни один механизм недоступен, опасный плейбук не применяется.
4. **Подтверждение только новой сессией.** Enter в TUI или CLI открывает новое SSH-соединение тем же маршрутом; только оно снимает таймер. Старая сессия подтвердить не может.
5. **GR-1**: перед `PasswordAuthentication no` открывается отдельная сессия строго по ключу.
6. **GR-3 с учётом Tor**: через Tor exit-IP в whitelist не попадает, jail включается в мягком режиме до подтверждения.

## Файлы

`~/.config/bastion/` на macOS/Linux, `%AppData%\Bastion` на Windows (или `$BASTION_HOME`): `inventory.yaml`, `settings.yaml`, `known_hosts`, `journal.jsonl`, `playbooks/` (свои YAML), `reports/`.

## Разработка

```
go build ./... && go test ./...
go run ./cmd/fakesshd -authorized-key ~/.ssh/id_ed25519.pub   # локальный sshd с Linux-фикстурами
BASTION_HOME=/tmp/bh bastion add fake root@127.0.0.1:2222 --key ~/.ssh/id_ed25519
```

`cmd/fakesshd` — только для разработки: исполняет команды через `/bin/sh`, подменяет вывод скриптов сбора фикстурами и переписывает `/var/backups/bastion` во временный каталог. Отрисовку экранов TUI можно выгрузить: `BASTION_RENDER_DIR=/tmp/r go test ./internal/tui/`.

Проверка маршрута через Tor без реального сервера: поднимите onion-сервис поверх fakesshd (`HiddenServiceDir`, `HiddenServicePort 22 127.0.0.1:2222` в отдельном torrc), добавьте `<hostname>.onion` с маршрутом `tor` — системный Tor на `127.0.0.1:9050` достучится до него. Так проверены подключение, статистика, терминал, GR-3 и полный цикл GR-4 (бэкап → `at` → подтверждение новой сессией).

## Структура

```
main.go             десктоп-приложение (Wails)
internal/desktop    Wails-биндинги: сессии, события, промпты, плейбуки, PTY
frontend/           Svelte 5 UI: screens/, components/, lib/
cmd/bastion         CLI (cobra) и запуск TUI
cmd/fakesshd        dev-инструмент (с настоящим PTY для терминала)
internal/config     пути и настройки
internal/inventory  серверы, маршруты (YAML)
internal/transport  dialer-цепочка: direct / socks5 / http / tor
internal/sshx       SSH-клиент, host keys, auth, диагностика
internal/remote     интерфейс Runner + Fake для тестов
internal/stats      batched-сбор статистики, парсер, детект окружения
internal/security   28 проверок, score, приоритеты
internal/report     Markdown / JSON
internal/playbook   схема YAML, движок, guard rails, watchdog
internal/journal    журнал изменений
internal/ui         тема, бейджи, gauge, sparkline, кольцо score
internal/tui        экраны Bubble Tea
playbooks/          встроенные плейбуки
```
